package lab

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func call(t *testing.T, s *Store, service, action string, params Params) map[string]any {
	t.Helper()
	// Match the JSON representation received from HTTP, including arrays and numeric values.
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	var p Params
	if err = json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	out, err := s.transaction(func(st *State) (any, error) {
		return execute(st, service, action, p, "http://127.0.0.1:4566")
	})
	if err != nil {
		t.Fatalf("%s/%s: %v", service, action, err)
	}
	raw, err = json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err = json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func assertStepExpected(t *testing.T, step Step, result map[string]any) {
	t.Helper()
	raw, err := json.Marshal(step.Expected)
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]any
	if err = json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	for path, want := range expected {
		var got any = result
		for _, key := range strings.Split(path, ".") {
			m, ok := got.(map[string]any)
			if !ok {
				t.Fatalf("%s: missing result path %s in %v", step.Title, path, result)
			}
			got = m[key]
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %s = %v, want %v", step.Title, path, got, want)
		}
	}
}

func TestSQSVisibilityReceiptRotationAndRestart(t *testing.T) {
	s := testStore(t)
	queue := call(t, s, "sqs", "CreateQueue", Params{"QueueName": "jobs"})["QueueUrl"]
	call(t, s, "sqs", "SendMessage", Params{"QueueUrl": queue, "MessageBody": "work"})
	receive := call(t, s, "sqs", "ReceiveMessage", Params{"QueueUrl": queue})
	msg := receive["Messages"].([]any)[0].(map[string]any)
	receipt := msg["ReceiptHandle"]
	if n := len(call(t, s, "sqs", "ReceiveMessage", Params{"QueueUrl": queue})["Messages"].([]any)); n != 0 {
		t.Fatal("received an invisible message")
	}
	reopened, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(call(t, reopened, "sqs", "ReceiveMessage", Params{"QueueUrl": queue})["Messages"].([]any)); n != 0 {
		t.Fatal("restart lost visibility timeout")
	}
	call(t, reopened, "sqs", "ChangeMessageVisibility", Params{"QueueUrl": queue, "ReceiptHandle": receipt, "VisibilityTimeout": 0})
	receive = call(t, reopened, "sqs", "ReceiveMessage", Params{"QueueUrl": queue})
	msg = receive["Messages"].([]any)[0].(map[string]any)
	if receipt == msg["ReceiptHandle"] {
		t.Fatal("redelivery did not rotate receipt")
	}
	_, err = reopened.transaction(func(st *State) (any, error) {
		return sqsAction(st, "DeleteMessage", Params{"QueueUrl": queue, "ReceiptHandle": receipt}, "")
	})
	if err == nil {
		t.Fatal("old receipt accepted")
	}
	call(t, reopened, "sqs", "DeleteMessage", Params{"QueueUrl": queue, "ReceiptHandle": msg["ReceiptHandle"]})
	if n := len(call(t, reopened, "sqs", "ReceiveMessage", Params{"QueueUrl": queue})["Messages"].([]any)); n != 0 {
		t.Fatal("deleted message returned")
	}
}

func TestSNSEventBridgeFanoutAndAtomicFailure(t *testing.T) {
	s := testStore(t)
	for _, name := range []string{"billing", "shipping"} {
		call(t, s, "sqs", "CreateQueue", Params{"QueueName": name})
	}
	topic := call(t, s, "sns", "CreateTopic", Params{"Name": "orders"})["TopicArn"]
	for _, name := range []string{"billing", "shipping"} {
		call(t, s, "sns", "Subscribe", Params{"TopicArn": topic, "Protocol": "sqs", "Endpoint": arn("sqs", name)})
	}
	call(t, s, "eventbridge", "PutRule", Params{"Name": "orders", "Source": "shop", "TargetService": "sns", "Target": topic})
	nonmatching := call(t, s, "eventbridge", "PutEvent", Params{"Source": "other", "DetailType": "Order", "Detail": Params{}})
	if len(nonmatching["MatchedRules"].([]any)) != 0 {
		t.Fatal("nonmatching event delivered")
	}
	call(t, s, "eventbridge", "PutEvent", Params{"Source": "shop", "DetailType": "Order", "Detail": Params{"id": 1}})
	for _, name := range []string{"billing", "shipping"} {
		messages := call(t, s, "sqs", "ReceiveMessage", Params{"QueueUrl": queueURL("http://127.0.0.1:4566", name), "VisibilityTimeout": 0})["Messages"].([]any)
		if len(messages) != 1 {
			t.Fatalf("expected fanout to %s", name)
		}
		var envelope map[string]any
		if err := json.Unmarshal([]byte(messages[0].(map[string]any)["Body"].(string)), &envelope); err != nil || envelope["Type"] != "Notification" {
			t.Fatal("SNS notification envelope missing")
		}
	}
	fn := call(t, s, "lambda", "CreateFunction", Params{"Name": "invalid-target", "Handler": "sum"})["Id"]
	call(t, s, "eventbridge", "PutRule", Params{"Name": "fails", "Source": "shop", "TargetService": "lambda", "Target": fn})
	before, _ := os.ReadFile(s.path)
	_, err := s.transaction(func(st *State) (any, error) {
		return learningAction(st, "eventbridge", "PutEvent", Params{"Source": "shop", "DetailType": "Order", "Detail": map[string]any{"id": 2}})
	})
	after, _ := os.ReadFile(s.path)
	if err == nil || !bytes.Equal(before, after) {
		t.Fatal("failed delivery did not roll back all changes")
	}
}

func TestDynamoCompositeKeyNumericNormalizationAndUnsupportedConditions(t *testing.T) {
	s := testStore(t)
	call(t, s, "dynamodb", "CreateTable", Params{
		"TableName": "orders", "BillingMode": "PAY_PER_REQUEST",
		"KeySchema":            []Key{{"owner", "HASH"}, {"sequence", "RANGE"}},
		"AttributeDefinitions": []Params{{"AttributeName": "owner", "AttributeType": "S"}, {"AttributeName": "sequence", "AttributeType": "N"}},
	})
	for _, n := range []string{"1", "2"} {
		call(t, s, "dynamodb", "PutItem", Params{"TableName": "orders", "Item": Params{"owner": Params{"S": "a"}, "sequence": Params{"N": n}, "active": Params{"BOOL": true}}})
	}
	got := call(t, s, "dynamodb", "GetItem", Params{"TableName": "orders", "Key": Params{"owner": Params{"S": "a"}, "sequence": Params{"N": "1.0"}}})
	if got["Item"] == nil {
		t.Fatal("equivalent numeric keys did not match")
	}
	count := call(t, s, "dynamodb", "Scan", Params{"TableName": "orders"})["Count"]
	if count != float64(2) {
		t.Fatalf("sort keys overwrote each other: %v", count)
	}
	_, err := s.transaction(func(st *State) (any, error) {
		return dynamoAction(st, "PutItem", Params{"TableName": "orders", "ConditionExpression": "attribute_not_exists(owner)"})
	})
	if err == nil || !strings.Contains(err.Error(), "NotImplemented") {
		t.Fatal("unsupported condition silently ignored")
	}
}

func TestInfrastructureLifecycleAndIAM(t *testing.T) {
	s := testStore(t)
	vpc := call(t, s, "vpc", "CreateVPC", Params{"Name": "main", "CIDR": "10.0.0.0/16"})["Id"]
	subnet := call(t, s, "vpc", "CreateSubnet", Params{"Name": "private", "VpcId": vpc, "CIDR": "10.0.1.0/24", "Access": "private"})["Id"]
	for _, cidr := range []string{"10.0.1.128/25", "10.1.0.0/24", "10.0.2.0/29", "::/64"} {
		_, err := s.transaction(func(st *State) (any, error) {
			return learningAction(st, "vpc", "CreateSubnet", Params{"Name": "bad", "VpcId": vpc, "CIDR": cidr, "Access": "private"})
		})
		if err == nil {
			t.Fatalf("accepted invalid subnet %s", cidr)
		}
	}
	instance := call(t, s, "ec2", "RunInstance", Params{"Name": "web", "SubnetId": subnet, "InstanceType": "t3.micro"})["Id"]
	db := call(t, s, "rds", "CreateDatabase", Params{"Name": "db", "SubnetId": subnet, "Engine": "postgres"})["Id"]
	check := Params{"InstanceId": instance, "DatabaseId": db}
	if call(t, s, "rds", "CheckConnection", check)["Reachable"] != true {
		t.Fatal("same VPC connection failed")
	}
	call(t, s, "ec2", "StopInstance", Params{"Id": instance})
	if call(t, s, "rds", "CheckConnection", check)["Reachable"] != false {
		t.Fatal("stopped instance can connect")
	}
	call(t, s, "ec2", "TerminateInstance", Params{"Id": instance})
	_, err := s.transaction(func(st *State) (any, error) {
		return learningAction(st, "ec2", "StartInstance", Params{"Id": instance})
	})
	if err == nil {
		t.Fatal("terminated instance restarted")
	}
	policy := call(t, s, "iam", "CreatePolicy", Params{"Name": "test", "Statements": []Params{
		{"Effect": "Allow", "Action": "s3:*", "Resource": "arn:aws:s3:::demo/*"},
		{"Effect": "Deny", "Action": "s3:*", "Resource": "arn:aws:s3:::demo/private/*"},
	}})["Id"]
	for resource, expected := range map[string]string{
		"arn:aws:s3:::demo/public/a/b": "allowed",
		"arn:aws:s3:::demo/private/a":  "explicitDeny",
		"arn:aws:s3:::other/a":         "implicitDeny",
	} {
		got := call(t, s, "iam", "Simulate", Params{"Id": policy, "Action": "s3:GetObject", "Resource": resource})
		if got["Decision"] != expected {
			t.Fatalf("permission for %s: %v", resource, got)
		}
	}
}

func TestPersistenceFailureDoesNotCommitAndCorruptionFails(t *testing.T) {
	s := testStore(t)
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, []byte("block"), 0600); err != nil {
		t.Fatal(err)
	}
	s.path = filepath.Join(blocker, "state.json")
	_, err := s.transaction(func(st *State) (any, error) {
		return s3Action(st, "CreateBucket", Params{"Bucket": "must-not-commit"})
	})
	if err == nil || len(s.data.Buckets) != 0 {
		t.Fatal("failed persistence committed in-memory state")
	}
	if _, err := Open(blocker); err == nil {
		t.Fatal("corrupt state accepted")
	}
}

func TestLabGuidedStepsAreExecutableAndPersistent(t *testing.T) {
	for _, definition := range labs {
		t.Run(definition.ID, func(t *testing.T) {
			s := testStore(t)
			out, err := s.transaction(func(st *State) (any, error) { return deployLab(st, definition.ID, "http://127.0.0.1:4566") })
			if err != nil {
				t.Fatal(err)
			}
			initial, err := s.transaction(func(st *State) (any, error) { return checkLab(st, definition.ID) })
			if err != nil {
				t.Fatal(err)
			}
			pending := false
			for _, check := range initial.(map[string]any)["checks"].([]map[string]any) {
				pending = pending || check["passed"] == false
			}
			if !pending {
				t.Fatal("deployment alone incorrectly completes the exercise")
			}
			var connections []bool
			var deliveries []int
			var receipts []string
			var messageIDs []string
			for _, step := range out.(map[string]any)["steps"].([]Step) {
				result := call(t, s, step.Service, step.Action, step.Params)
				assertStepExpected(t, step, result)
				switch definition.ID {
				case "isolation":
					if step.Action == "CheckConnection" {
						connections = append(connections, result["Reachable"].(bool))
					}
				case "routing":
					if step.Action == "PutEvent" {
						deliveries = append(deliveries, len(result["MatchedRules"].([]any)))
					}
				case "queues":
					if step.Action == "ReceiveMessage" {
						messages := result["Messages"].([]any)
						deliveries = append(deliveries, len(messages))
						if len(messages) > 0 {
							message := messages[0].(map[string]any)
							receipts = append(receipts, message["ReceiptHandle"].(string))
							messageIDs = append(messageIDs, message["MessageId"].(string))
						}
					}
				case "observability":
					if step.Action == "Invoke" {
						expected := any("ORDER CONFIRMED")
						if step.Params["Id"] == out.(map[string]any)["resources"].(map[string]any)["total"] {
							expected = float64(42)
						}
						if result["Result"] != expected {
							t.Fatalf("unexpected handler output: %v, want %v", result, expected)
						}
					}
				case "catalog":
					if step.Action == "Scan" && result["Count"] != float64(2) {
						t.Fatalf("replacing/deleting a composite key produced wrong count: %v", result)
					}
					if step.Action == "GetItem" && obj(step.Params, "Key")["sku"].(map[string]any)["S"] == "pen" && result["Item"] != nil {
						t.Fatal("deleted composite key still returned an item")
					}
				}
			}
			switch definition.ID {
			case "isolation":
				if !reflect.DeepEqual(connections, []bool{true, false, false, true}) {
					t.Fatalf("wrong connectivity sequence: %v", connections)
				}
			case "routing":
				if !reflect.DeepEqual(deliveries, []int{2, 2, 0, 1}) {
					t.Fatalf("routing did not honor source/type and audit wildcard: %v", deliveries)
				}
			case "queues":
				if !reflect.DeepEqual(deliveries, []int{1, 1, 2, 0}) || messageIDs[0] != messageIDs[1] || receipts[0] == receipts[1] {
					t.Fatalf("redelivery/visibility experiment failed: %v, %v, %v", deliveries, messageIDs, receipts)
				}
			}
			reopened, err := Open(s.path)
			if err != nil {
				t.Fatal(err)
			}
			checked, err := reopened.transaction(func(st *State) (any, error) { return checkLab(st, definition.ID) })
			if err != nil {
				t.Fatal(err)
			}
			for _, check := range checked.(map[string]any)["checks"].([]map[string]any) {
				if check["passed"] != true {
					t.Fatalf("guided steps failed check: %v", check)
				}
			}
			before, err := os.ReadFile(s.path)
			if err != nil {
				t.Fatal(err)
			}
			again, err := reopened.transaction(func(st *State) (any, error) { return deployLab(st, definition.ID, "http://localhost:9000") })
			if err != nil || again == nil {
				t.Fatalf("reopening lab failed: %v", err)
			}
			after, err := os.ReadFile(s.path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("reopening a lab changed its persisted resources")
			}
		})
	}
}

func TestLabsCoexistWithoutCompletingEachOther(t *testing.T) {
	s := testStore(t)
	for _, definition := range labs {
		out, err := s.transaction(func(st *State) (any, error) {
			return deployLab(st, definition.ID, "http://127.0.0.1:4566")
		})
		if err != nil {
			t.Fatalf("deploying %s alongside other labs: %v", definition.ID, err)
		}
		for _, step := range out.(map[string]any)["steps"].([]Step) {
			result := call(t, s, step.Service, step.Action, step.Params)
			assertStepExpected(t, step, result)
		}
	}
	for _, definition := range labs {
		out, err := s.transaction(func(st *State) (any, error) { return checkLab(st, definition.ID) })
		if err != nil {
			t.Fatal(err)
		}
		for _, check := range out.(map[string]any)["checks"].([]map[string]any) {
			if check["passed"] != true {
				t.Fatalf("other labs interfered with %s: %v", definition.ID, check)
			}
		}
	}
}

func TestLabNameConflictsPreserveExistingState(t *testing.T) {
	for _, example := range []struct {
		lab, service, action string
		params               Params
	}{
		{"storage", "s3", "CreateBucket", Params{"Bucket": "lab-storage-backup"}},
		{"catalog", "dynamodb", "CreateTable", Params{
			"TableName": "lab-catalog", "BillingMode": "PAY_PER_REQUEST",
			"KeySchema": []Key{{"id", "HASH"}}, "AttributeDefinitions": []Params{{"AttributeName": "id", "AttributeType": "S"}},
		}},
		{"queues", "sqs", "CreateQueue", Params{"QueueName": "lab-queues"}},
		{"routing", "sqs", "CreateQueue", Params{"QueueName": "lab-routing-cancelled"}},
		{"observability", "cloudwatch", "PutMetric", Params{"Name": "Lab/Observability/OrdersProcessed", "Value": 99, "Unit": "Count"}},
	} {
		t.Run(example.lab, func(t *testing.T) {
			s := testStore(t)
			call(t, s, example.service, example.action, example.params)
			before, err := os.ReadFile(s.path)
			if err != nil {
				t.Fatal(err)
			}
			_, err = s.transaction(func(st *State) (any, error) {
				return deployLab(st, example.lab, "http://127.0.0.1:4566")
			})
			if e, ok := err.(*APIError); !ok || e.Code != "ResourceConflict" {
				t.Fatalf("expected explicit resource conflict, got %v", err)
			}
			after, err := os.ReadFile(s.path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("failed lab deployment modified existing resources")
			}
		})
	}
}

func TestHTTPProtocolsBinaryAndLocalGuards(t *testing.T) {
	server := httptest.NewServer(NewServer(testStore(t)))
	defer server.Close()
	send := func(method, path, body string, headers map[string]string) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res, b
	}
	if res, _ := send("PUT", "/test-bucket", "", nil); res.StatusCode != 200 {
		t.Fatal("S3 CreateBucket failed")
	}
	payload := "\x00\xff\x01hello"
	if res, _ := send("PUT", "/test-bucket/dir/a%20b", payload, nil); res.StatusCode != 200 {
		t.Fatal("S3 PutObject failed")
	}
	if res, b := send("GET", "/test-bucket/dir/a%20b", "", nil); res.StatusCode != 200 || string(b) != payload {
		t.Fatal("S3 binary round trip failed")
	}
	if res, b := send("GET", "/test-bucket?list-type=2&prefix=dir/", "", nil); res.StatusCode != 200 || !bytes.Contains(b, []byte("<Key>dir/a b</Key>")) {
		t.Fatalf("S3 ListObjectsV2: %s", b)
	}
	if res, b := send("GET", "/test-bucket?list-type=2&encoding-type=url", "", nil); res.StatusCode != 200 || !bytes.Contains(b, []byte("<Key>dir%2Fa%20b</Key>")) || !bytes.Contains(b, []byte("<EncodingType>url</EncodingType>")) {
		t.Fatalf("S3 encoded keys for SDK auto-decoding: %s", b)
	}
	if res, _ := send("DELETE", "/test-bucket", "", nil); res.StatusCode != 409 {
		t.Fatal("non-empty bucket deleted")
	}
	if res, _ := send("GET", "/test-bucket/dir/a%20b", "", map[string]string{"Range": "bytes=0-1"}); res.StatusCode != 501 {
		t.Fatal("unsupported Range silently ignored")
	}
	if res, _ := send("POST", "/", `{"QueueName":"jobs"}`, map[string]string{"X-Amz-Target": "AmazonSQS.CreateQueue"}); res.StatusCode != 200 {
		t.Fatal("SQS JSON protocol failed")
	}
	if res, b := send("POST", "/", `{"TableName":"absent"}`, map[string]string{"X-Amz-Target": "DynamoDB_20120810.DescribeTable"}); res.StatusCode != 400 || !bytes.Contains(b, []byte("ResourceNotFoundException")) {
		t.Fatal("DynamoDB JSON error failed")
	}
	if res, b := send("POST", "/", "Action=CreateTopic&Version=2010-03-31&Name=notifications", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}); res.StatusCode != 200 || !bytes.Contains(b, []byte("<TopicArn>")) {
		t.Fatalf("SNS Query XML failed: %s", b)
	}
	for _, body := range []string{`{"service":"sqs"}{}`, `{"service":`} {
		if res, _ := send("POST", "/api/execute", body, nil); res.StatusCode != 400 {
			t.Fatal("invalid JSON accepted")
		}
	}
	if res, _ := send("POST", "/api/execute", `{}`, map[string]string{"Origin": "https://evil.example"}); res.StatusCode != 403 {
		t.Fatal("cross-origin mutation accepted")
	}
	req := httptest.NewRequest("GET", "http://evil.example/api/state", nil)
	rec := httptest.NewRecorder()
	NewServer(testStore(t)).ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatal("DNS rebinding host accepted")
	}
	if res, b := send("GET", "/console/", "", nil); res.StatusCode != 200 || !bytes.Contains(b, []byte("Cloud Dojo")) {
		t.Fatal("embedded console not served")
	}
}

func TestConcurrentQueueSendsDoNotLoseMessages(t *testing.T) {
	s := testStore(t)
	call(t, s, "sqs", "CreateQueue", Params{"QueueName": "jobs"})
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.transaction(func(st *State) (any, error) {
				return sqsAction(st, "SendMessage", Params{"QueueUrl": queueURL("", "jobs"), "MessageBody": "work"}, "")
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if len(s.data.Queues["jobs"].Messages) != 12 {
		t.Fatal("concurrent update lost messages")
	}
}
