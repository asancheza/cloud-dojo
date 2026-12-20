package lab

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

type CodeExample struct {
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Language string `json:"language"`
	Code     string `json:"code"`
}

var nativeActions = map[string][]string{
	"s3":       {"CreateBucket", "ListBuckets", "HeadBucket", "DeleteBucket", "PutObject", "GetObject", "HeadObject", "DeleteObject", "ListObjectsV2"},
	"sqs":      {"CreateQueue", "ListQueues", "GetQueueUrl", "DeleteQueue", "PurgeQueue", "SendMessage", "ReceiveMessage", "DeleteMessage", "ChangeMessageVisibility", "GetQueueAttributes"},
	"sns":      {"CreateTopic", "ListTopics", "DeleteTopic", "Subscribe", "Unsubscribe", "ListSubscriptionsByTopic", "Publish"},
	"dynamodb": {"CreateTable", "ListTables", "DescribeTable", "DeleteTable", "PutItem", "GetItem", "DeleteItem", "Scan"},
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func pythonString(value string) string {
	// JSON string syntax is also valid Python string syntax for these generated literals.
	raw, _ := json.Marshal(value)
	return string(raw)
}

func sdkOperation(action string) string {
	var out strings.Builder
	runes := []rune(action)
	for i, r := range runes {
		if unicode.IsUpper(r) && i > 0 && (unicode.IsLower(runes[i-1]) || i+1 < len(runes) && unicode.IsLower(runes[i+1])) {
			out.WriteByte('_')
		}
		out.WriteRune(unicode.ToLower(r))
	}
	return out.String()
}

func stepExamples(step Step, base string) ([]CodeExample, error) {
	payload, err := json.Marshal(map[string]any{"service": step.Service, "action": step.Action, "params": step.Params})
	if err != nil {
		return nil, fmt.Errorf("generate example for %s/%s: %w", step.Service, step.Action, err)
	}
	endpoint := strings.TrimRight(base, "/") + "/api/execute"
	curl := "curl --fail-with-body --silent --show-error \\\n  " + shellQuote(endpoint) +
		" \\\n  --header 'Content-Type: application/json' \\\n  --data-binary " + shellQuote(string(payload))
	localPython := `import json
from urllib.error import HTTPError
from urllib.request import Request, urlopen

payload = json.loads(` + pythonString(string(payload)) + `)
request = Request(
    ` + pythonString(endpoint) + `,
    data=json.dumps(payload).encode("utf-8"),
    headers={"Content-Type": "application/json"},
)
try:
    with urlopen(request, timeout=10) as response:
        print(response.read().decode("utf-8"))
except HTTPError as error:
    print(error.read().decode("utf-8"))
    raise
`
	examples := []CodeExample{}
	if slices.Contains(nativeActions[step.Service], step.Action) {
		cli, sdk, err := nativeExamples(step, base)
		if err != nil {
			return nil, err
		}
		examples = append(examples,
			CodeExample{"aws-cli", "AWS CLI / compatible protocol, local endpoint", "bash", cli},
			CodeExample{"boto3", "Python / boto3, local endpoint", "python", sdk},
		)
	}
	examples = append(examples,
		CodeExample{"local-curl", "curl / local educational API, not a native API", "bash", curl},
		CodeExample{"local-python", "Python / standard library, local educational API", "python", localPython},
	)
	return examples, nil
}

func nativeExamples(step Step, base string) (string, string, error) {
	params := Params{}
	for key, value := range step.Params {
		params[key] = value
	}
	body := ""
	if step.Service == "s3" && step.Action == "PutObject" {
		var ok bool
		body, ok = params["Body"].(string)
		if !ok {
			return "", "", invalid("The S3 PutObject example requires a string Body")
		}
		delete(params, "Body")
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return "", "", err
	}
	service := step.Service
	if service == "s3" {
		service = "s3api"
	}
	operation := sdkOperation(step.Action)
	command := "aws --endpoint-url " + shellQuote(base) + " --region us-east-1 --output json \\\n  " + service + " " + strings.ReplaceAll(operation, "_", "-")
	cli := command + " \\\n  --cli-input-json " + shellQuote(string(raw))
	if step.Service == "s3" && step.Action == "GetObject" {
		// AWS CLI's streaming download customization requires these explicit flags.
		cli = command + " \\\n  --bucket " + shellQuote(text(params, "Bucket")) + " --key " + shellQuote(text(params, "Key"))
	}
	if step.Service == "s3" && (step.Action == "PutObject" || step.Action == "GetObject") {
		// Isolate temporary files and keep shell metacharacters in object content inert.
		setup := "(\n  set -eu\n  object_file=$(mktemp)\n  trap 'rm -f \"$object_file\"' EXIT\n"
		if step.Action == "PutObject" {
			setup += "  printf '%s' " + shellQuote(body) + " > \"$object_file\"\n"
			cli += " \\\n  --body \"$object_file\""
		} else {
			cli += " \"$object_file\"\ncat \"$object_file\""
		}
		cli = setup + "  " + strings.ReplaceAll(cli, "\n", "\n  ") + "\n)"
	}
	allParams, err := json.Marshal(step.Params)
	if err != nil {
		return "", "", err
	}
	sdk := `# Requires Python 3 and a recent boto3: python3 -m pip install boto3
import json
import sys
from pprint import pprint
import boto3
from botocore.config import Config

client = boto3.client(
    ` + pythonString(step.Service) + `,
    endpoint_url=` + pythonString(base) + `,
    region_name="us-east-1",
    aws_access_key_id="test",
    aws_secret_access_key="test",
    config=Config(
        s3={"addressing_style": "path"},
        request_checksum_calculation="when_required",
        response_checksum_validation="when_required",
        retries={"max_attempts": 0},
    ),
)
params = json.loads(` + pythonString(string(allParams)) + ")\n"
	if step.Service == "s3" && step.Action == "PutObject" {
		sdk += "params[\"Body\"] = params[\"Body\"].encode(\"utf-8\")\n"
	}
	sdk += "response = client." + operation + "(**params)\n"
	if step.Service == "s3" && step.Action == "GetObject" {
		sdk += "sys.stdout.buffer.write(response[\"Body\"].read())\n"
	} else {
		sdk += "pprint(response)\n"
	}
	return cli, sdk, nil
}
