package lab

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func rejectedCall(t *testing.T, s *Store, service, action string, p Params, status int) {
	t.Helper()
	before, err := json.Marshal(s.data)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.transaction(func(st *State) (any, error) { return labExecute(st, service, action, p, "http://127.0.0.1:4566") })
	if err == nil {
		t.Fatalf("%s/%s unexpectedly succeeded", service, action)
	}
	if status != 0 {
		api, ok := err.(*APIError)
		if !ok || api.Status != status {
			t.Fatalf("expected status %d, got %v", status, err)
		}
	}
	after, err := json.Marshal(s.data)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("rejected %s/%s changed state", service, action)
	}
}

func testCluster(t *testing.T, s *Store, provider, name string) string {
	t.Helper()
	spec := specFor(provider)
	networkAction, networkField := "CreateNetwork", "ID"
	if provider == "aws" {
		networkAction, networkField = "CreateVPC", "Id"
	}
	network := call(t, s, spec.network, networkAction, Params{"Name": name, "CIDR": "10.90.0.0/16"})[networkField]
	subnets := []any{}
	for i, cidr := range []string{"10.90.1.0/24", "10.90.2.0/24"} {
		p := Params{"Name": []string{"app", "data"}[i], "NetworkId": network, "CIDR": cidr}
		if provider == "aws" {
			delete(p, "NetworkId")
			p["VpcId"] = network
			p["Access"] = "private"
		}
		subnets = append(subnets, call(t, s, spec.network, "CreateSubnet", p)[networkField])
	}
	return call(t, s, kubeServiceName(provider), "CreateCluster", Params{"Name": name, "NetworkId": network, "SubnetIds": subnets})["Id"].(string)
}

func TestCloudStorageDocumentsLogsAndLegacyState(t *testing.T) {
	s := testStore(t)
	call(t, s, "s3", "CreateBucket", Params{"Bucket": "shared-name"})
	call(t, s, "s3", "PutObject", Params{"Bucket": "shared-name", "Key": "hello", "Body": "aws-only"})
	legacy, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(legacy, []byte(`"Clouds"`)) || bytes.Contains(legacy, []byte(`"Clusters"`)) {
		t.Fatal("old state gained optional fields")
	}
	reopened, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"azure", "gcp"} {
		spec := specFor(provider)
		field, create, put, get := "Bucket", "CreateBucket", "PutObject", "GetObject"
		if provider == "azure" {
			field, create, put, get = "Container", "CreateContainer", "PutBlob", "GetBlob"
		}
		call(t, reopened, spec.storage, create, Params{field: "shared-name"})
		call(t, reopened, spec.storage, put, Params{field: "shared-name", "Key": "hello", "Body": provider + "-only"})
		if got := call(t, reopened, spec.storage, get, Params{field: "shared-name", "Key": "hello"})["Body"]; got != provider+"-only" {
			t.Fatal(got)
		}
		call(t, reopened, spec.documents, "CreateCollection", Params{"Collection": "orders"})
		for _, value := range []string{"old", provider} {
			call(t, reopened, spec.documents, "PutDocument", Params{"Collection": "orders", "Id": "o1", "Document": Params{"value": value}})
		}
		got := call(t, reopened, spec.documents, "GetDocument", Params{"Collection": "orders", "Id": "o1"})
		if got["Document"].(map[string]any)["value"] != provider {
			t.Fatal(got)
		}
	}
	rejectedCall(t, reopened, "azure.storage", "CreateBucket", Params{"Bucket": "wrong-provider"}, 0)
	rejectedCall(t, reopened, "gcp.storage", "CreateContainer", Params{"Container": "wrong-provider"}, 0)
	rejectedCall(t, reopened, "azure.storage", "GetBlob", Params{"Container": "shared-name", "Bucket": "ignored", "Key": "hello"}, 501)
	call(t, reopened, "azure.cosmos", "DeleteDocument", Params{"Collection": "orders", "Id": "o1"})
	if call(t, reopened, "gcp.firestore", "GetDocument", Params{"Collection": "orders", "Id": "o1"})["Exists"] != true {
		t.Fatal("Azure delete changed GCP")
	}
	if string(reopened.data.Buckets["shared-name"]["hello"].Data) != "aws-only" {
		t.Fatal("cloud storage changed AWS")
	}
	for _, provider := range []string{"aws", "azure", "gcp"} {
		logs := call(t, reopened, specFor(provider).logs, "Logs", Params{})["Events"].([]any)
		if len(logs) == 0 {
			t.Fatal("missing logs for " + provider)
		}
		for _, raw := range logs {
			service := raw.(map[string]any)["service"].(string)
			if provider == "aws" && strings.Contains(service, ".") || provider != "aws" && !strings.HasPrefix(service, provider+".") {
				t.Fatalf("foreign log %s in %s", service, provider)
			}
		}
	}
	persisted, err := Open(reopened.path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(reopened.data, persisted.data) {
		t.Fatal("multicloud state did not survive restart")
	}
}

func TestCloudSubscriptionsLocksAndAckIsolation(t *testing.T) {
	for _, provider := range []string{"azure", "gcp"} {
		t.Run(provider, func(t *testing.T) {
			s := testStore(t)
			service := specFor(provider).messages
			call(t, s, service, "CreateTopic", Params{"Name": "orders"})
			for _, sub := range []string{"billing", "shipping"} {
				call(t, s, service, "CreateSubscription", Params{"Name": sub, "Topic": "orders"})
			}
			published := call(t, s, service, "Publish", Params{"Topic": "orders", "Body": "work"})
			if published["DeliveredSubscriptions"] != float64(2) {
				t.Fatal(published)
			}
			receive, ack, receipt := "Pull", "Acknowledge", "AckId"
			if provider == "azure" {
				receive, ack, receipt = "ReceiveMessage", "CompleteMessage", "LockToken"
			}
			message := call(t, s, service, receive, Params{"Subscription": "billing"})["Messages"].([]any)[0].(map[string]any)
			if len(call(t, s, service, receive, Params{"Subscription": "billing"})["Messages"].([]any)) != 0 {
				t.Fatal("locked message redelivered")
			}
			oldReceipt := message[receipt]
			reopened, err := Open(s.path)
			if err != nil {
				t.Fatal(err)
			}
			if len(call(t, reopened, service, receive, Params{"Subscription": "billing"})["Messages"].([]any)) != 0 {
				t.Fatal("restart lost lock")
			}
			rejectedCall(t, reopened, service, ack, Params{"Subscription": "shipping", receipt: oldReceipt}, 400)
			_, err = reopened.transaction(func(st *State) (any, error) {
				st.Clouds[provider].Subscriptions["billing"].Queue.Messages[0].VisibleAt = 0
				return nil, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			rejectedCall(t, reopened, service, ack, Params{"Subscription": "billing", receipt: oldReceipt}, 400)
			message = call(t, reopened, service, receive, Params{"Subscription": "billing"})["Messages"].([]any)[0].(map[string]any)
			if message[receipt] == oldReceipt || message["DeliveryCount"] != float64(2) {
				t.Fatal("redelivery did not rotate receipt/count")
			}
			rejectedCall(t, reopened, service, ack, Params{"Subscription": "billing", receipt: oldReceipt}, 400)
			call(t, reopened, service, ack, Params{"Subscription": "billing", receipt: message[receipt]})
			shipping := call(t, reopened, service, receive, Params{"Subscription": "shipping"})["Messages"].([]any)
			if len(shipping) != 1 || shipping[0].(map[string]any)["MessageId"] != published["MessageId"] {
				t.Fatal("ack affected independent subscription")
			}
			call(t, reopened, service, ack, Params{"Subscription": "shipping", receipt: shipping[0].(map[string]any)[receipt]})
			if len(call(t, reopened, service, receive, Params{"Subscription": "billing"})["Messages"].([]any)) != 0 {
				t.Fatal("ack did not remove message")
			}
		})
	}
}

func TestKubeProviderAndSubnetValidation(t *testing.T) {
	s := testStore(t)
	aws := testCluster(t, s, "aws", "aws-cluster")
	azure := testCluster(t, s, "azure", "azure-cluster")
	gcp := testCluster(t, s, "gcp", "gcp-cluster")
	for _, provider := range []string{"aws", "azure", "gcp"} {
		service := kubeServiceName(provider)
		clusters := call(t, s, service, "List", Params{})["Clusters"].(map[string]any)
		if len(clusters) != 1 {
			t.Fatal("cluster list contains other providers")
		}
		for _, id := range []string{aws, azure, gcp} {
			if s.data.Clusters[id].Provider != provider {
				rejectedCall(t, s, service, "DescribeCluster", Params{"ClusterId": id}, 404)
			}
		}
	}
	c := s.data.Clusters[aws]
	rejectedCall(t, s, "eks", "CreateCluster", Params{"Name": "single", "SubnetIds": c.SubnetIDs[:1]}, 400)
	rejectedCall(t, s, "eks", "CreateCluster", Params{"Name": "duplicate", "SubnetIds": []string{c.SubnetIDs[0], c.SubnetIDs[0]}}, 400)
	rejectedCall(t, s, "azure.aks", "CreateCluster", Params{"Name": "foreign", "NetworkId": c.NetworkID, "SubnetIds": c.SubnetIDs}, 400)
	rejectedCall(t, s, "gcp.gke", "CreateCluster", Params{"Name": "foreign", "NetworkId": s.data.Clusters[azure].NetworkID, "SubnetIds": s.data.Clusters[azure].SubnetIDs}, 400)
	rejectedCall(t, s, "eks", "ConfigureAutoscaler", Params{"ClusterId": aws, "Enabled": "true"}, 400)
	rejectedCall(t, s, "eks", "ApplyDeployment", Params{"ClusterId": aws, "Name": "bad", "Image": "demo", "Replicas": 1.5}, 400)
}

func TestKubeSchedulingCapacityAndUnhealthyReservations(t *testing.T) {
	for _, tc := range []struct {
		name, reason, failure string
		cpu, memory, maxPods  int
	}{
		{"cpu", "InsufficientCPU", "", 750, 128, 10}, {"memory", "InsufficientMemory", "", 100, 384, 10},
		{"max-pods", "TooManyPods", "", 100, 128, 1}, {"crash-reserves-cpu", "InsufficientCPU", "CrashLoopBackOff", 750, 128, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &KubeCluster{NodeGroups: map[string]*KubeNodeGroup{"workers": {Name: "workers", NodeCount: 1, CPUPerNode: 1000, MemoryMiB: 512, MaxPods: tc.maxPods}},
				Deployments: map[string]*KubeDeployment{"apps/web": {Name: "web", Namespace: "apps", Replicas: 2, CPURequest: tc.cpu, MemoryMiB: tc.memory, Failure: tc.failure}}}
			reconcileKube(c)
			if c.Pods[0].Node == "" || c.Pods[1].Status != "Pending" || c.Pods[1].Reason != tc.reason {
				t.Fatal(c.Pods)
			}
			if c.Nodes[0].AllocatedCPU != tc.cpu || c.Nodes[0].AllocatedMemory != tc.memory || c.Nodes[0].AllocatedPods != 1 {
				t.Fatal(c.Nodes)
			}
			if tc.failure != "" && (c.Pods[0].Status != tc.failure || c.Pods[0].Ready) {
				t.Fatal(c.Pods)
			}
		})
	}
}

func TestKubeHPARoundingAndAutoscalerLimits(t *testing.T) {
	s := testStore(t)
	id := testCluster(t, s, "azure", "scale")
	run := func(action string, p Params) map[string]any {
		p["ClusterId"] = id
		return call(t, s, "azure.aks", action, p)
	}
	run("CreateNodeGroup", Params{"Name": "workers", "NodeCount": 1, "MaxSize": 2, "CPUPerNode": 2000})
	deployment := Params{"Name": "web", "Replicas": 2, "Image": "demo", "CPURequest": 500}
	run("ApplyDeployment", deployment)
	run("ApplyHPA", Params{"Name": "web", "Deployment": "web", "MinReplicas": 1, "MaxReplicas": 5, "TargetCPU": 60})
	rejectedCall(t, s, "azure.aks", "RunHPA", Params{"ClusterId": id, "Name": "web"}, 400)
	run("SetLoad", Params{"Name": "web", "CPUUtilization": 70})
	if result := run("RunHPA", Params{"Name": "web"}); result["DesiredReplicas"] != float64(3) {
		t.Fatal(result)
	}
	run("SetLoad", Params{"Name": "web", "CPUUtilization": 0})
	if result := run("RunHPA", Params{"Name": "web"}); result["DesiredReplicas"] != float64(1) || result["Limited"] != true {
		t.Fatal(result)
	}
	run("SetFailure", Params{"Deployment": "web", "Failure": "ReadinessProbeFailed"})
	if result := run("RunHPA", Params{"Name": "web"}); result["Reason"] != "NoReadyMetrics" {
		t.Fatal(result)
	}
	run("ConfigureAutoscaler", Params{"Enabled": true})
	deployment["Replicas"], deployment["CPURequest"] = 1, 4000
	run("ApplyDeployment", deployment)
	if result := run("RunAutoscaler", Params{}); result["AddedNodes"] != float64(0) || result["PendingPods"] != float64(1) {
		t.Fatal(result)
	}
	deployment["Replicas"], deployment["CPURequest"] = 5, 1500
	run("ApplyDeployment", deployment)
	if result := run("RunAutoscaler", Params{}); result["AddedNodes"] != float64(1) || result["PendingPods"] != float64(3) {
		t.Fatal(result)
	}
	if result := run("RunAutoscaler", Params{}); result["AddedNodes"] != float64(0) {
		t.Fatal("autoscaler exceeded maximum", result)
	}
}

func TestKubeEndpointReadinessAndIngressPathBoundaries(t *testing.T) {
	s := testStore(t)
	id := testCluster(t, s, "gcp", "network")
	run := func(action string, p Params) map[string]any {
		p["ClusterId"] = id
		return call(t, s, "gcp.gke", action, p)
	}
	run("CreateNodeGroup", Params{"Name": "workers"})
	run("ApplyDeployment", Params{"Name": "web", "Namespace": "apps", "Image": "demo", "Replicas": 2})
	for name, selector := range map[string]map[string]string{"web": {"app": "web"}, "missing": {"absent": ""}} {
		out := run("ApplyService", Params{"Name": name, "Namespace": "apps", "Selector": selector, "Port": 80, "TargetPort": 8080})
		want := 2
		if name == "missing" {
			want = 0
		}
		if len(out["Endpoints"].([]any)) != want {
			t.Fatal(out)
		}
	}
	out := run("ApplyService", Params{"Name": "wrong-port", "Namespace": "apps", "Selector": map[string]string{"app": "web"}, "Port": 80, "TargetPort": 9090})
	if len(out["Endpoints"].([]any)) != 0 {
		t.Fatal(out)
	}
	run("ConfigureIngress", Params{"Enabled": true})
	for name, route := range map[string]struct{ prefix, service string }{"root": {"/", "missing"}, "api": {"/api", "web"}} {
		run("ApplyIngress", Params{"Name": name, "Namespace": "apps", "Host": "shop.invalid", "PathPrefix": route.prefix, "Service": route.service, "Port": 80})
	}
	for _, path := range []string{"/api", "/api/orders"} {
		if out := run("CheckIngress", Params{"Host": "shop.invalid", "Path": path}); out["Allowed"] != true {
			t.Fatal(out)
		}
	}
	if out := run("CheckIngress", Params{"Host": "shop.invalid", "Path": "/apix"}); out["Reason"] != "NoReadyEndpoints" {
		t.Fatal("path prefix ignored segment boundary", out)
	}
	run("ApplyNetworkPolicy", Params{"Name": "deny", "Namespace": "apps"})
	if out := run("CheckIngress", Params{"Host": "shop.invalid", "Path": "/api"}); out["Reason"] != "NetworkPolicyDenied" {
		t.Fatal(out)
	}
	run("ApplyNetworkPolicy", Params{"Name": "allow-service-port", "Namespace": "apps", "AllowedNamespaces": []string{"ingress-system"}, "AllowedPorts": []int{80}})
	if out := run("CheckIngress", Params{"Host": "shop.invalid", "Path": "/api"}); out["Allowed"] != false {
		t.Fatal("policy used external port", out)
	}
	run("ApplyNetworkPolicy", Params{"Name": "allow-target-port", "Namespace": "apps", "AllowedNamespaces": []string{"ingress-system"}, "AllowedPorts": []int{8080}})
	if out := run("CheckIngress", Params{"Host": "shop.invalid", "Path": "/api"}); out["ReachableEndpoints"] != float64(2) {
		t.Fatal("allow policies not additive", out)
	}
	run("SetFailure", Params{"Deployment": "web", "Namespace": "apps", "Failure": "ReadinessProbeFailed"})
	if out := run("CheckIngress", Params{"Host": "shop.invalid", "Path": "/api"}); out["Reason"] != "NoReadyEndpoints" {
		t.Fatal(out)
	}
}

func TestKubeWorkloadRequestsEnforceProviderBoundIdentity(t *testing.T) {
	s := testStore(t)
	refs := map[string]map[string]any{}
	for _, provider := range []string{"aws", "azure", "gcp"} {
		name := specFor(provider).managed + "-identity"
		out, err := s.transaction(func(st *State) (any, error) { return deployLab(st, name, "http://127.0.0.1:4566") })
		if err != nil {
			t.Fatal(err)
		}
		refs[provider] = out.(map[string]any)["resources"].(map[string]any)
	}
	for _, provider := range []string{"aws", "azure", "gcp"} {
		t.Run(provider, func(t *testing.T) {
			ref := refs[provider]
			service := kubeServiceName(provider)
			bucket, operation, target := "Bucket", "GetObject", "storage"
			if provider == "aws" {
				target = "s3"
			}
			if provider == "azure" {
				bucket, operation = "Container", "GetBlob"
			}
			request := Params{"ClusterId": ref["cluster"], "Namespace": "apps", "Deployment": "web", "Service": target, "Operation": operation, "Params": Params{bucket: ref["storage"], "Key": "public/config.json"}}
			rejectedCall(t, s, service, "WorkloadRequest", request, 403)
			binding := Params{"ClusterId": ref["cluster"], "Namespace": "apps", "ServiceAccount": "app-reader", "PolicyId": ref["policy"]}
			call(t, s, service, "BindIdentity", binding)
			result := call(t, s, service, "WorkloadRequest", request)
			if result["Authorized"] != true || result["Result"].(map[string]any)["Body"] != "educational content" {
				t.Fatal(result)
			}
			request["Params"].(Params)["Key"] = "private/token.txt"
			rejectedCall(t, s, service, "WorkloadRequest", request, 403)
			request["Operation"] = "PutObject"
			if provider == "azure" {
				request["Operation"] = "PutBlob"
			}
			request["Params"] = Params{bucket: ref["storage"], "Key": "public/unauthorized", "Body": "must not persist"}
			rejectedCall(t, s, service, "WorkloadRequest", request, 403)
			request["Params"].(Params)["Key"] = "public/config.json"
			request["Operation"] = operation
			call(t, s, service, "SetFailure", Params{"ClusterId": ref["cluster"], "Namespace": "apps", "Deployment": "web", "Failure": "CrashLoopBackOff"})
			rejectedCall(t, s, service, "WorkloadRequest", request, 403)
			if provider != "aws" {
				binding["PolicyId"] = refs["aws"]["policy"]
				rejectedCall(t, s, service, "BindIdentity", binding, 404)
			}
			if provider == "azure" {
				binding["PolicyId"] = refs["gcp"]["policy"]
				rejectedCall(t, s, service, "BindIdentity", binding, 404)
			}
			if provider == "gcp" {
				binding["PolicyId"] = refs["azure"]["policy"]
				rejectedCall(t, s, service, "BindIdentity", binding, 404)
			}
		})
	}
}
