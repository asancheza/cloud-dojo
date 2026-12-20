package lab

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

func TestLabStepExamplesUseCorrectInterfaces(t *testing.T) {
	const base = "http://127.0.0.1:9876"
	for _, definition := range labs {
		t.Run(definition.ID, func(t *testing.T) {
			s := testStore(t)
			out, err := s.transaction(func(st *State) (any, error) { return deployLab(st, definition.ID, base) })
			if err != nil {
				t.Fatal(err)
			}
			for _, step := range out.(map[string]any)["steps"].([]Step) {
				native := step.Service == "s3" || step.Service == "sqs" || step.Service == "sns" || step.Service == "dynamodb"
				want := 2
				if native {
					want = 4
				}
				if len(step.Examples) != want {
					t.Fatalf("%s/%s: %d examples, want %d", step.Service, step.Action, len(step.Examples), want)
				}
				body, err := json.Marshal(map[string]any{"service": step.Service, "action": step.Action, "params": step.Params})
				if err != nil {
					t.Fatal(err)
				}
				for _, example := range step.Examples {
					if !strings.Contains(example.Code, base) {
						t.Fatal("example lost the request's local endpoint")
					}
					switch example.Kind {
					case "aws-cli":
						if !native || !strings.Contains(example.Code, "--endpoint-url "+shellQuote(base)) || strings.Contains(example.Code, "/api/execute") {
							t.Fatal(example)
						}
					case "boto3":
						if !native || !strings.Contains(example.Code, "endpoint_url="+pythonString(base)) || !strings.Contains(example.Code, "client."+sdkOperation(step.Action)+"(**params)") {
							t.Fatal(example)
						}
					case "local-curl":
						if !strings.Contains(example.Code, "--data-binary "+shellQuote(string(body))) || !strings.Contains(example.Title, "not a native API") {
							t.Fatal(example)
						}
					case "local-python":
						if !strings.Contains(example.Code, "json.loads("+pythonString(string(body))+")") || !strings.Contains(example.Code, "from urllib.request import Request, urlopen") {
							t.Fatal(example)
						}
					default:
						t.Fatal("unknown example kind: " + example.Kind)
					}
				}
			}
		})
	}
}

func TestNativeExamplesPreserveObjectBodyAndOperations(t *testing.T) {
	for action, want := range map[string]string{"PutObject": "put_object", "ListObjectsV2": "list_objects_v2", "GetQueueUrl": "get_queue_url", "ListSubscriptionsByTopic": "list_subscriptions_by_topic"} {
		if got := sdkOperation(action); got != want {
			t.Fatalf("%s = %s, want %s", action, got, want)
		}
	}
	step := Step{Service: "s3", Action: "PutObject", Params: Params{"Bucket": "demo", "Key": "a file's name.txt", "Body": "line 1\n'quoted' $HOME \"literal\" ñ 😀"}}
	before, err := json.Marshal(step.Params)
	if err != nil {
		t.Fatal(err)
	}
	examples, err := stepExamples(step, "http://127.0.0.1:4567")
	if err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(step.Params)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("generating examples mutated the executable step")
	}
	if !strings.Contains(examples[0].Code, "--body \"$object_file\"") || !strings.Contains(examples[0].Code, shellQuote(step.Params["Body"].(string))) {
		t.Fatal("S3 CLI lost object bytes")
	}
	if !strings.Contains(examples[1].Code, `params["Body"] = params["Body"].encode("utf-8")`) {
		t.Fatal("SDK body was not encoded")
	}
	step.Action = "GetObject"
	delete(step.Params, "Body")
	examples, err = stepExamples(step, "http://127.0.0.1:4567")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(examples[0].Code, "cat \"$object_file\"") || !strings.Contains(examples[1].Code, `sys.stdout.buffer.write(response["Body"].read())`) {
		t.Fatal("S3 download is not displayed")
	}
	if !strings.Contains(examples[0].Code, "--bucket 'demo' --key "+shellQuote("a file's name.txt")) {
		t.Fatal("AWS CLI streaming GetObject requires explicit bucket/key flags")
	}
}

func TestShellQuotePreservesLiteralInput(t *testing.T) {
	for _, value := range []string{"", "a file's name.txt", "$HOME \"quotes\"\nnext line", "Unicode ñ 😀"} {
		out, err := exec.Command("sh", "-c", "printf '%s' "+shellQuote(value)).CombinedOutput()
		if err != nil || string(out) != value {
			t.Fatalf("shell round trip: %q, %v", out, err)
		}
	}
}

func TestExampleErrorsAreNotHidden(t *testing.T) {
	if _, err := stepExamples(Step{Service: "s3", Action: "PutObject", Params: Params{"Body": 42}}, "http://127.0.0.1:4567"); err == nil {
		t.Fatal("invalid body generated a success-shaped example")
	}
	if _, err := stepExamples(Step{Service: "eks", Action: "DescribeCluster", Params: Params{"bad": make(chan int)}}, "http://127.0.0.1:4567"); err == nil {
		t.Fatal("unserializable params were ignored")
	}
	examples, err := stepExamples(Step{Service: "eks", Action: "CreateCluster", Params: Params{}}, "http://127.0.0.1:4567")
	if err != nil {
		t.Fatal(err)
	}
	for _, example := range examples {
		if example.Kind == "aws-cli" || example.Kind == "boto3" {
			t.Fatal("educational EKS was presented as a native API")
		}
	}
}
