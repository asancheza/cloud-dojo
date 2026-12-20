package lab

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestGuidedS3RecognizesNativeObjectUploads(t *testing.T) {
	s := testStore(t)
	progress := guidedCall(t, s, "storage", false)
	server := NewServer(s)
	for i := 0; i < 3; i++ {
		step := progress["step"].(Step)
		path := "/" + text(step.Params, "Bucket")
		if step.Action == "PutObject" {
			path += "/" + text(step.Params, "Key")
		}
		request := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:4567"+path, strings.NewReader(text(step.Params, "Body")))
		if contentType := text(step.Params, "ContentType"); contentType != "" {
			request.Header.Set("Content-Type", contentType)
		}
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatal(response.Code, response.Body.String())
		}
		progress = guidedCall(t, s, "storage", true)
		if progress["verification"].(map[string]any)["passed"] != true {
			t.Fatal("native S3 request did not satisfy the step", progress)
		}
	}
}

func guidedCall(t *testing.T, s *Store, id string, verify bool) map[string]any {
	t.Helper()
	out, err := s.transaction(func(st *State) (any, error) {
		if verify {
			return verifyGuidedLab(st, id, "http://127.0.0.1:4567")
		}
		return startGuidedLab(st, id, "http://127.0.0.1:4567")
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.(map[string]any)
}

func TestAllGuidedLabsRequireManualCommandsFromCreation(t *testing.T) {
	for _, definition := range labs {
		t.Run(definition.ID, func(t *testing.T) {
			s := testStore(t)
			before, err := trackedState(&s.data)
			if err != nil {
				t.Fatal(err)
			}
			progress := guidedCall(t, s, definition.ID, false)
			after, err := trackedState(&s.data)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, after) {
				t.Fatal("starting the lab provisioned resources")
			}
			server := &Server{store: s}
			for progress["finished"] != true {
				index := progress["completed"].(int)
				refused := guidedCall(t, s, definition.ID, true)
				if refused["verification"].(map[string]any)["passed"] != false || refused["completed"] != index {
					t.Fatal("unchecked command advanced the lab")
				}
				step := progress["step"].(Step)
				raw, err := json.Marshal(step.Params)
				if err != nil {
					t.Fatal(err)
				}
				var params Params
				if err = json.Unmarshal(raw, &params); err != nil {
					t.Fatal(err)
				}
				if _, err = server.run(step.Service, step.Action, params, "http://127.0.0.1:4567"); err != nil {
					t.Fatalf("step %d %s/%s: %v", index, step.Service, step.Action, err)
				}
				reopened, err := Open(s.path)
				if err != nil {
					t.Fatal(err)
				}
				s = reopened
				server.store = s
				progress = guidedCall(t, s, definition.ID, true)
				if progress["verification"].(map[string]any)["passed"] != true {
					t.Fatalf("step %d %s: %v", index, step.Title, progress)
				}
			}
			for _, check := range progress["checks"].([]map[string]any) {
				if check["passed"] != true {
					t.Fatal(check)
				}
			}
		})
	}
}

func TestGuidedChecksRejectWrongParamsAndSubsequentChanges(t *testing.T) {
	s := testStore(t)
	server := &Server{store: s}
	progress := guidedCall(t, s, "storage", false)
	step := progress["step"].(Step)
	if _, err := server.run("s3", "CreateBucket", Params{"Bucket": "wrong-bucket"}, "http://127.0.0.1:4567"); err != nil {
		t.Fatal(err)
	}

	if guidedCall(t, s, "storage", true)["completed"] != 0 {
		t.Fatal("wrong resource satisfied a step")
	}
	if _, err := server.run(step.Service, step.Action, step.Params, "http://127.0.0.1:4567"); err != nil {
		t.Fatal(err)
	}
	if _, err := server.run("s3", "DeleteBucket", step.Params, "http://127.0.0.1:4567"); err != nil {
		t.Fatal(err)
	}
	if guidedCall(t, s, "storage", true)["completed"] != 0 {
		t.Fatal("deleted resource satisfied a step")
	}
	if _, err := server.run(step.Service, step.Action, step.Params, "http://127.0.0.1:4567"); err != nil {
		t.Fatal(err)
	}
	if guidedCall(t, s, "storage", true)["completed"] != 1 {
		t.Fatal("recovered step did not advance")
	}
}

func TestGuidedChecksRequireExpectedCommandResult(t *testing.T) {
	s := testStore(t)
	server := &Server{store: s}
	progress := guidedCall(t, s, "eks-debugging", false)
	for s.data.GuidedLabs["eks-debugging"].Current < s.data.GuidedLabs["eks-debugging"].SetupCount {
		step := progress["step"].(Step)
		if _, err := server.run(step.Service, step.Action, step.Params, "http://127.0.0.1:4567"); err != nil {
			t.Fatal(err)
		}
		progress = guidedCall(t, s, "eks-debugging", true)
	}
	step := progress["step"].(Step)
	if len(step.Expected) == 0 {
		t.Fatal("diagnosis step needs expected results")
	}
	failure := Params{"ClusterId": step.Params["ClusterId"], "Namespace": "apps", "Deployment": "web", "Failure": ""}
	if _, err := server.run("eks", "SetFailure", failure, "http://127.0.0.1:4567"); err != nil {
		t.Fatal(err)
	}
	if _, err := server.run(step.Service, step.Action, step.Params, "http://127.0.0.1:4567"); err != nil {
		t.Fatal(err)
	}
	if got := guidedCall(t, s, "eks-debugging", true); got["verification"].(map[string]any)["passed"] != false {
		t.Fatal("unexpected response satisfied the step")
	}
	failure["Failure"] = "CrashLoopBackOff"
	if _, err := server.run("eks", "SetFailure", failure, "http://127.0.0.1:4567"); err != nil {
		t.Fatal(err)
	}
	if _, err := server.run(step.Service, step.Action, step.Params, "http://127.0.0.1:4567"); err != nil {
		t.Fatal(err)
	}
	if got := guidedCall(t, s, "eks-debugging", true); got["verification"].(map[string]any)["passed"] != true {
		t.Fatal("corrected response was not accepted")
	}
}

func TestGuidedChangesInAnotherCloudDoNotInvalidateCreatedResources(t *testing.T) {
	s := testStore(t)
	server := &Server{store: s}
	for _, id := range []string{"azure-network", "gcp-network"} {
		step := guidedCall(t, s, id, false)["step"].(Step)
		if _, err := server.run(step.Service, step.Action, step.Params, "http://127.0.0.1:4567"); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"azure-network", "gcp-network"} {
		if got := guidedCall(t, s, id, true); got["verification"].(map[string]any)["passed"] != true {
			t.Fatal("unrelated provider invalidated the step", got)
		}
	}
}

func TestGuidedResumeRefreshesDisplayTextWithoutChangingSavedCommands(t *testing.T) {
	s := testStore(t)
	server := &Server{store: s}
	progress := guidedCall(t, s, "storage", false)
	for progress["completed"].(int) <= s.data.GuidedLabs["storage"].SetupCount {
		step := progress["step"].(Step)
		if _, err := server.run(step.Service, step.Action, step.Params, "http://127.0.0.1:4567"); err != nil {
			t.Fatal(err)
		}
		progress = guidedCall(t, s, "storage", true)
	}
	current := progress["completed"].(int)
	params := progress["step"].(Step).Params
	wantTitle := progress["step"].(Step).Title
	wantHistory := progress["completed_titles"]
	if _, err := s.transaction(func(st *State) (any, error) {
		for i := st.GuidedLabs["storage"].SetupCount; i < len(st.GuidedLabs["storage"].Plan); i++ {
			st.GuidedLabs["storage"].Plan[i].Step.Title = "Paso guardado en espanol"
		}
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	resumed := guidedCall(t, reopened, "storage", false)
	if resumed["completed"] != current || resumed["step"].(Step).Title != wantTitle || !reflect.DeepEqual(resumed["completed_titles"], wantHistory) || !reflect.DeepEqual(resumed["step"].(Step).Params, params) {
		t.Fatal("resuming changed saved commands/progress or retained outdated display text", resumed)
	}
	if guidedCall(t, reopened, "storage", true)["completed"] != current {
		t.Fatal("translation skipped a manual step")
	}
}
