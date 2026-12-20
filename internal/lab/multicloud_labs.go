package lab

import (
	"encoding/json"
	"fmt"
	"strings"
)

type cloudSpec struct {
	provider, managed, storage, messages, documents, network, compute, functions, identity, logs string
}

func specFor(provider string) cloudSpec {
	switch provider {
	case "azure":
		return cloudSpec{provider, "aks", "azure.storage", "azure.servicebus", "azure.cosmos", "azure.network", "azure.compute", "azure.functions", "azure.identity", "azure.monitor"}
	case "gcp":
		return cloudSpec{provider, "gke", "gcp.storage", "gcp.pubsub", "gcp.firestore", "gcp.network", "gcp.compute", "gcp.functions", "gcp.iam", "gcp.logging"}
	default:
		return cloudSpec{"aws", "eks", "s3", "sqs", "dynamodb", "vpc", "ec2", "lambda", "iam", "cloudwatch"}
	}
}

func multiCloudLabCatalog() []Lab {
	out := []Lab{}
	for _, provider := range []string{"aws", "azure", "gcp"} {
		spec := specFor(provider)
		if provider != "aws" {
			networkName, messageName, docName := "Azure VNet and Virtual Machines", "Azure Service Bus", "Cosmos DB"
			if provider == "gcp" {
				networkName, messageName, docName = "Google VPC and Compute Engine", "Google Pub/Sub", "Firestore"
			}
			out = append(out,
				Lab{ID: provider + "-network", Provider: provider, Track: "foundations", Title: networkName, Level: "01 / Infrastructure",
					Summary:  "Build a modeled local network, two subnets and a VM. Practice addressing and stopping/starting.",
					Flow:     []string{"IPv4 network", "Application subnet", "Simulated VM", "Second subnet"},
					Learn:    []string{"Subnets must belong to the network and must not overlap.", "A VM is associated with a subnet from the same provider.", "Stopping and starting changes metadata: no operating system runs."},
					Reality:  "Shared educational model, not Azure ARM or the Google Compute API. No packets, routes, gateways, zones, disks, SSH or firewall rules. A real Google Cloud VPC is global with regional subnets; this model uses an aggregate educational CIDR.",
					Template: "# Local blueprint, NOT an executable template\nNetwork: IPv4 /16\nSubnets:\n  app: /24\n  data: /24\nVM:\n  Subnet: app\n  State: running"},
				Lab{ID: provider + "-events", Provider: provider, Track: "foundations", Title: messageName + ": independent subscriptions", Level: "02 / Messaging",
					Summary:  "Publish an event to a topic and read it from two subscriptions with independent backlogs.",
					Flow:     []string{"Publisher", "Topic", "Billing subscription", "Shipping subscription"},
					Learn:    []string{"Each subscription retains its own copy of the messages.", "Receiving locks the message for 30 seconds but does not delete it.", "As an extension, acknowledge with CompleteMessage/LockToken in Azure or Acknowledge/AckId in Google Cloud."},
					Reality:  "Simplified names and API in a single local workspace. No filters, sessions, ordering, DLQ, network retries or real delivery guarantees. Azure uses an educational PeekLock; GCP uses a fixed 30-second ack deadline.",
					Template: "# Local blueprint, NOT an executable template\nTopic: lab-events\nSubscriptions:\n  - billing\n  - shipping\nReceive: one delivery per call\nAcknowledgement: manual, using the returned receipt"},
				Lab{ID: provider + "-data", Provider: provider, Track: "foundations", Title: "Functions, objects and " + docName, Level: "03 / Data and functions",
					Summary:  "Invoke a built-in function and manually save a document and its JSON file.",
					Flow:     []string{"Uppercase function", "JSON document", "Stored object", "Manual inspection"},
					Learn:    []string{"A function receives a payload and returns a result.", "Documents are identified by collection and ID.", "Writing the document and the file are independent manual steps."},
					Reality:  "No function runtime, triggers, SQL, queries, indexes, RUs, Cosmos partition keys, Firestore rules or transactions. The shared document store only models collection, ID and JSON, not the full semantics of these products.",
					Template: "# Local blueprint, NOT an executable template\nFunction: { Handler: uppercase }\nCollection: lab-documents\nDocument: { id: order-001, status: PROCESSED }\nStorage: receipts/order-001.json\nWorkflow: manual steps, not an automatic pipeline"},
			)
		}
		for i, scenario := range []struct {
			id, title, summary string
			learn              []string
		}{
			{"basics", "Deployments, pods and Services", "Deploy replicas, reserve CPU/memory and expose logical internal and LoadBalancer endpoints.", []string{"The control plane does not provide node capacity.", "Requests reserve capacity; they are not actual usage.", "Only Ready pods matching the selector and targetPort become endpoints."}},
			{"scaling", "HPA and node capacity", "Request more replicas than fit, distinguish HPA from autoscaling and recover capacity.", []string{"HPA changes replicas; it does not create nodes.", "The calculation is ceil(replicas * observed CPU / target), clamped to min/max.", "The local autoscaler only scales up when invoked and never exceeds MaxSize; node scale-down is manual."}},
			{"debugging", "Pending, CrashLoopBackOff and recovery", "Diagnose insufficient CPU and injected startup, image and readiness failures.", []string{"Pending means the scheduler could not allocate capacity.", "A failing container still reserves node resources.", "Failed readiness prevents a pod from becoming an endpoint; fix the failure and check again."}},
			{"networking", "Ingress and NetworkPolicy", "Apply default deny, allow specific clients and enable access through a logical Ingress.", []string{"Selected NetworkPolicies are additive: one sufficient Allow rule permits ingress.", "The policy port is the pod's targetPort, not the Service's external port.", "An Ingress object needs a controller; ConfigureIngress models it without installing anything."}},
			{"identity", "Workload identity and data access", "Bind a local policy to the ServiceAccount and perform authorized reads/writes against simulated services.", []string{"Workload identity belongs to the namespace and ServiceAccount, not the node.", "Access is denied by default without a binding.", "WorkloadRequest derives permission from the target and enforces the policy before accessing data."}},
		} {
			level := 10 + i
			if provider != "aws" {
				level = 4 + i
			}
			template := "# Educational reference; NOT applied with kubectl\napiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: web\n  namespace: apps\nspec:\n  replicas: 2\n  selector:\n    matchLabels: {app: web}\n  template:\n    metadata:\n      labels: {app: web}\n    spec:\n      serviceAccountName: app-reader\n      containers:\n        - name: web\n          image: lab/demo:v1 # fictional tag; not downloaded\n          ports: [{containerPort: 8080}]\n          resources:\n            requests: {cpu: 500m, memory: 128Mi}\n---\napiVersion: v1\nkind: Service\nmetadata: {name: web, namespace: apps}\nspec:\n  selector: {app: web}\n  ports: [{port: 80, targetPort: 8080}]"
			switch scenario.id {
			case "scaling":
				template += "\n---\n# Local HPA: min=2, max=6, target CPU=50%\n# Manually supplied load: 200% of the request.\n# 2 replicas -> ceil(2 * 200 / 50) = 8 -> clamped to 6.\n# Node: 1000m; pod: 500m -> 2 pods per node.\n# 6 replicas require 3 nodes in this exercise."
			case "debugging":
				template += "\n---\n# Initial local scenario:\n# 1 node with 1000m; 2 replicas requesting 750m.\n# First pod: injected CrashLoopBackOff.\n# Second pod: Pending, InsufficientCPU.\n# Remediation: 2 nodes and SetFailure with empty Failure."
			case "networking":
				template += "\n---\napiVersion: networking.k8s.io/v1\nkind: NetworkPolicy\nmetadata: {name: default-deny, namespace: apps}\nspec:\n  podSelector: {}\n  policyTypes: [Ingress]\n  ingress: []\n# The local API adds Allow policies by namespace and port.\n# Ingress: shop.invalid -> Service web:80 -> pods:8080."
			case "identity":
				template += "\n---\n# Educational binding, not a Kubernetes manifest:\n# namespace apps + ServiceAccount app-reader -> local policy\n# Allows reading public/*, denies private/* and allows writing\n# to the lab's table/collection.\n# Does NOT configure OIDC, STS, IRSA, Pod Identity or real federation."
			}
			out = append(out, Lab{ID: spec.managed + "-" + scenario.id, Provider: provider, Track: "kubernetes",
				Title: strings.ToUpper(spec.managed) + ": " + scenario.title, Level: fmt.Sprintf("%02d / Advanced Kubernetes", level),
				Summary: scenario.summary, Flow: []string{strings.ToUpper(spec.managed) + " / control plane", "Node group / capacity", "Pods / reconciliation", "Services and policies"},
				Learn: scenario.learn, Template: template,
				Reality: "A deterministic simulation shared by EKS, AKS and GKE, not the Kubernetes API or kubectl/CLI compatibility. No containers, kubelet, CNI, DNS, registry, load balancer, real CPU or identity agents. Reconciliation is synchronous and load/failures are entered manually. YAML illustrates concepts and is not executed."})
		}
	}
	return out
}

func parseCloudLab(name string) (cloudSpec, string, bool) {
	prefix, scenario, ok := strings.Cut(name, "-")
	if !ok {
		return cloudSpec{}, "", false
	}
	provider := map[string]string{"eks": "aws", "aks": "azure", "gke": "gcp", "azure": "azure", "gcp": "gcp"}[prefix]
	if provider == "" {
		return cloudSpec{}, "", false
	}
	return specFor(provider), scenario, true
}

func labExecute(st *State, service, action string, p Params, base string) (map[string]any, error) {
	// Normalization also makes programmatic lab setup obey the same JSON types as HTTP.
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	var params Params
	if err = json.Unmarshal(raw, &params); err != nil {
		return nil, err
	}
	out, err := execute(st, service, action, params, base)
	if err != nil {
		return nil, err
	}
	raw, err = json.Marshal(out)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	err = json.Unmarshal(raw, &result)
	return result, err
}

func deployMultiCloudLab(st *State, name, base string) (map[string]any, error) {
	spec, scenario, ok := parseCloudLab(name)
	if !ok {
		return nil, missing("Lab", name)
	}
	refs := map[string]any{}
	run := func(service, action string, p Params, ref, field string) error {
		m, err := labExecute(st, service, action, p, base)
		if err != nil {
			return err
		}
		if ref != "" {
			refs[ref] = m[field]
		}
		return nil
	}
	kubernetes := strings.HasPrefix(name, spec.managed+"-")
	if !kubernetes {
		return deployCloudFoundation(st, spec, scenario, base)
	}
	clusterName := "lab-" + name
	for _, c := range st.Clusters {
		if c.Provider == spec.provider && c.Name == clusterName {
			return nil, &APIError{"ResourceConflict", "Cluster already exists: " + clusterName, 409}
		}
	}
	if scenario == "identity" {
		if spec.provider == "aws" {
			if st.Buckets[clusterName] != nil || st.Tables[clusterName] != nil {
				return nil, &APIError{"ResourceConflict", "Lab names already in use: " + clusterName, 409}
			}
		} else {
			cloud := cloudState(st, spec.provider)
			if cloud.Storage[clusterName] != nil || cloud.Collections[clusterName] != nil {
				return nil, &APIError{"ResourceConflict", "Lab names already in use: " + clusterName, 409}
			}
		}
	}
	var err error
	if spec.provider == "aws" {
		err = run("vpc", "CreateVPC", Params{"Name": clusterName, "CIDR": "10.160.0.0/16"}, "network", "Id")
		for i := 1; i <= 2 && err == nil; i++ {
			err = run("vpc", "CreateSubnet", Params{"Name": fmt.Sprintf("workers-%d", i), "VpcId": refs["network"], "CIDR": fmt.Sprintf("10.160.%d.0/24", i), "Access": "private"}, fmt.Sprintf("subnet%d", i), "Id")
		}
	} else {
		err = run(spec.network, "CreateNetwork", Params{"Name": clusterName, "CIDR": "10.160.0.0/16"}, "network", "ID")
		for i := 1; i <= 2 && err == nil; i++ {
			err = run(spec.network, "CreateSubnet", Params{"Name": fmt.Sprintf("workers-%d", i), "NetworkId": refs["network"], "CIDR": fmt.Sprintf("10.160.%d.0/24", i)}, fmt.Sprintf("subnet%d", i), "ID")
		}
	}
	if err != nil {
		return nil, err
	}
	if err = run(kubeServiceName(spec.provider), "CreateCluster", Params{"Name": clusterName, "NetworkId": refs["network"], "SubnetIds": []any{refs["subnet1"], refs["subnet2"]}}, "cluster", "Id"); err != nil {
		return nil, err
	}
	cpu, maxSize := 2000, 3
	if scenario == "scaling" || scenario == "debugging" {
		cpu = 1000
	}
	if err = run(kubeServiceName(spec.provider), "CreateNodeGroup", Params{"ClusterId": refs["cluster"], "Name": "workers", "NodeCount": 1, "MinSize": 1, "MaxSize": maxSize, "CPUPerNode": cpu, "MemoryMiB": 4096, "MaxPods": 20}, "", ""); err != nil {
		return nil, err
	}
	deploy := func(app, namespace string, replicas, cpu int, failure, sa string) error {
		return run(kubeServiceName(spec.provider), "ApplyDeployment", Params{"ClusterId": refs["cluster"], "Name": app, "Namespace": namespace, "Replicas": replicas, "CPURequest": cpu, "MemoryMiB": 128, "ContainerPort": 8080, "Image": "lab/demo:v1", "Failure": failure, "ServiceAccount": sa}, "", "")
	}
	switch scenario {
	case "basics":
	case "scaling":
		err = deploy("web", "apps", 2, 500, "", "default")
	case "debugging":
		err = deploy("web", "apps", 2, 750, "CrashLoopBackOff", "default")
	case "networking":
		err = deploy("web", "apps", 2, 500, "", "default")
		if err == nil {
			err = deploy("client", "clients", 1, 100, "", "default")
		}
		if err == nil {
			err = run(kubeServiceName(spec.provider), "ApplyService", Params{"ClusterId": refs["cluster"], "Name": "web", "Namespace": "apps", "Selector": map[string]string{"app": "web"}, "Port": 80, "TargetPort": 8080}, "", "")
		}
	case "identity":
		err = deploy("web", "apps", 1, 250, "", "app-reader")
		if err == nil {
			err = seedWorkloadData(st, spec, clusterName, refs, base)
		}
	default:
		return nil, missing("Scenario", scenario)
	}
	return refs, err
}

func seedWorkloadData(st *State, spec cloudSpec, name string, refs map[string]any, base string) error {
	refs["storage"], refs["data"] = name, name
	if spec.provider == "aws" {
		if _, err := labExecute(st, "s3", "CreateBucket", Params{"Bucket": name}, base); err != nil {
			return err
		}
		for _, key := range []string{"public/config.json", "private/token.txt"} {
			if _, err := labExecute(st, "s3", "PutObject", Params{"Bucket": name, "Key": key, "Body": "educational content"}, base); err != nil {
				return err
			}
		}
		if _, err := labExecute(st, "dynamodb", "CreateTable", Params{"TableName": name, "BillingMode": "PAY_PER_REQUEST",
			"KeySchema": []Key{{"id", "HASH"}}, "AttributeDefinitions": []map[string]string{{"AttributeName": "id", "AttributeType": "S"}}}, base); err != nil {
			return err
		}
		policy, err := labExecute(st, "iam", "CreatePolicy", Params{"Name": name, "Statements": []PolicyRule{
			{"Allow", "s3:GetObject", "arn:aws:s3:::" + name + "/*"}, {"Deny", "s3:GetObject", "arn:aws:s3:::" + name + "/private/*"},
			{"Allow", "dynamodb:PutItem", arn("dynamodb", "table/"+name)},
		}}, base)
		if err != nil {
			return err
		}
		refs["policy"] = policy["Id"]
		return nil
	}
	bucketField, create, put := "Bucket", "CreateBucket", "PutObject"
	if spec.provider == "azure" {
		bucketField, create, put = "Container", "CreateContainer", "PutBlob"
	}
	if _, err := labExecute(st, spec.storage, create, Params{bucketField: name}, base); err != nil {
		return err
	}
	for _, key := range []string{"public/config.json", "private/token.txt"} {
		if _, err := labExecute(st, spec.storage, put, Params{bucketField: name, "Key": key, "Body": "educational content"}, base); err != nil {
			return err
		}
	}
	if _, err := labExecute(st, spec.documents, "CreateCollection", Params{"Collection": name}, base); err != nil {
		return err
	}
	read, _, _, write := cloudPermissionNames(spec.provider)
	role, err := labExecute(st, spec.identity, "CreateRole", Params{"Name": name, "Statements": []PolicyRule{
		{"Allow", read, "storage/" + name + "/*"}, {"Deny", read, "storage/" + name + "/private/*"}, {"Allow", write, "documents/" + name + "/*"},
	}}, base)
	if err != nil {
		return err
	}
	refs["policy"] = role["ID"]
	return nil
}

func deployCloudFoundation(st *State, spec cloudSpec, scenario, base string) (map[string]any, error) {
	refs := map[string]any{}
	c := cloudState(st, spec.provider)
	name := "lab-" + spec.provider + "-" + scenario
	run := func(service, action string, p Params, ref, field string) error {
		out, err := labExecute(st, service, action, p, base)
		if err == nil && ref != "" {
			refs[ref] = out[field]
		}
		return err
	}
	var err error
	switch scenario {
	case "network":
		cidr := "10.120.0.0/16"
		subnet := "10.120.1.0/24"
		if spec.provider == "gcp" {
			cidr, subnet = "10.130.0.0/16", "10.130.1.0/24"
		}
		err = run(spec.network, "CreateNetwork", Params{"Name": name, "CIDR": cidr}, "network", "ID")
		if err == nil {
			err = run(spec.network, "CreateSubnet", Params{"Name": "app", "NetworkId": refs["network"], "CIDR": subnet}, "subnet", "ID")
		}
		size := "Standard_B1s"
		if spec.provider == "gcp" {
			size = "e2-micro"
		}
		if err == nil {
			err = run(spec.compute, "CreateVM", Params{"Name": "app", "NetworkId": refs["network"], "SubnetId": refs["subnet"], "Size": size}, "vm", "ID")
		}
	case "events":
		for _, sub := range []string{name + "-billing", name + "-shipping"} {
			if c.Subscriptions[sub] != nil {
				return nil, &APIError{"ResourceConflict", "Subscription already exists: " + sub, 409}
			}
		}
		if c.Topics[name] || c.Queues[name] != nil {
			return nil, &APIError{"ResourceConflict", "Topic/queue already exists: " + name, 409}
		}
		err = run(spec.messages, "CreateTopic", Params{"Name": name}, "", "")
		for _, sub := range []string{name + "-billing", name + "-shipping"} {
			if err == nil {
				err = run(spec.messages, "CreateSubscription", Params{"Name": sub, "Topic": name}, "", "")
			}
		}
		if err == nil && spec.provider == "azure" {
			err = run(spec.messages, "CreateQueue", Params{"Name": name}, "", "")
		}
		refs["topic"] = name
	case "data":
		if c.Storage[name] != nil || c.Collections[name] != nil {
			return nil, &APIError{"ResourceConflict", "Storage/collection already exists: " + name, 409}
		}
		field, action := "Bucket", "CreateBucket"
		if spec.provider == "azure" {
			field, action = "Container", "CreateContainer"
		}
		err = run(spec.storage, action, Params{field: name}, "", "")
		if err == nil {
			err = run(spec.documents, "CreateCollection", Params{"Collection": name}, "", "")
		}
		if err == nil {
			err = run(spec.functions, "CreateFunction", Params{"Name": name, "Handler": "uppercase"}, "function", "ID")
		}
		refs["storage"], refs["collection"] = name, name
	default:
		return nil, missing("Scenario", scenario)
	}
	return refs, err
}

func multiCloudLabSteps(name string, refs map[string]any) []Step {
	spec, scenario, ok := parseCloudLab(name)
	if !ok {
		return nil
	}
	steps := []Step{}
	add := func(title, service, action string, p, expected Params) {
		steps = append(steps, Step{Title: title, Service: service, Action: action, Params: p, Expected: expected})
	}
	if !strings.HasPrefix(name, spec.managed+"-") {
		return cloudFoundationSteps(spec, scenario, refs)
	}
	service := kubeServiceName(spec.provider)
	params := func(values Params) Params {
		p := Params{"ClusterId": refs["cluster"], "Namespace": "apps"}
		for key, value := range values {
			p[key] = value
		}
		return p
	}
	switch scenario {
	case "basics":
		add("1. Apply a Deployment with two replicas", service, "ApplyDeployment", params(Params{"Name": "web", "Replicas": 2, "CPURequest": 500, "MemoryMiB": 128, "Image": "lab/demo:v1", "ContainerPort": 8080}), Params{"ReadyReplicas": 2})
		add("2. Inspect pods and assigned nodes", service, "GetPods", params(Params{}), Params{"Count": 2, "Ready": 2, "Pending": 0})
		add("3. Create an internal Service", service, "ApplyService", params(Params{"Name": "web", "Selector": map[string]string{"app": "web"}, "Port": 80, "TargetPort": 8080, "Type": "ClusterIP"}), Params{"Type": "ClusterIP"})
		add("4. Create an educational LoadBalancer Service", service, "ApplyService", params(Params{"Name": "public-web", "Selector": map[string]string{"app": "web"}, "Port": 80, "TargetPort": 8080, "Type": "LoadBalancer"}), Params{"Type": "LoadBalancer"})
		add("5. Test logical access to the Service", service, "CheckConnection", params(Params{"FromNamespace": "apps", "FromDeployment": "web", "Service": "web", "Port": 80}), Params{"Allowed": true, "ReachableEndpoints": 2})
	case "scaling":
		add("1. HPA min 2, max 6 and target CPU 50%", service, "ApplyHPA", params(Params{"Name": "web", "Deployment": "web", "MinReplicas": 2, "MaxReplicas": 6, "TargetCPU": 50}), nil)
		add("2. Publish observed CPU at 200% of the request", service, "SetLoad", params(Params{"Name": "web", "CPUUtilization": 200}), nil)
		add("3. HPA requests 6 replicas; only two fit", service, "RunHPA", params(Params{"Name": "web"}), Params{"DesiredReplicas": 6, "ReadyReplicas": 2, "Limited": true})
		add("4. Observe four Pending pods", service, "GetPods", params(Params{}), Params{"Count": 6, "Ready": 2, "Pending": 4})
		add("5. Disabled autoscaler: no nodes created", service, "RunAutoscaler", Params{"ClusterId": refs["cluster"]}, Params{"Scaled": false, "Reason": "AutoscalerDisabled"})
		add("6. Enable the local autoscaler", service, "ConfigureAutoscaler", Params{"ClusterId": refs["cluster"], "Enabled": true}, Params{"Enabled": true})
		add("7. Reconcile capacity: add two nodes", service, "RunAutoscaler", Params{"ClusterId": refs["cluster"]}, Params{"AddedNodes": 2, "PendingPods": 0})
		add("8. Confirm six Ready pods", service, "GetPods", params(Params{}), Params{"Count": 6, "Ready": 6, "Pending": 0})
		add("9. Reduce load to 10%", service, "SetLoad", params(Params{"Name": "web", "CPUUtilization": 10}), nil)
		add("10. HPA scales down to its minimum of two", service, "RunHPA", params(Params{"Name": "web"}), Params{"DesiredReplicas": 2, "ReadyReplicas": 2})
		add("11. Manually reduce nodes to one", service, "ScaleNodeGroup", Params{"ClusterId": refs["cluster"], "NodeGroup": "workers", "NodeCount": 1}, nil)
	case "debugging":
		add("1. Observe one Pending pod and one CrashLoopBackOff", service, "GetPods", params(Params{}), Params{"Ready": 0, "Pending": 1, "Statuses.CrashLoopBackOff": 1})
		add("2. Diagnose causes and suggestions", service, "Diagnose", params(Params{}), Params{"Healthy": false})
		add("3. Scale up to two nodes", service, "ScaleNodeGroup", Params{"ClusterId": refs["cluster"], "NodeGroup": "workers", "NodeCount": 2}, nil)
		add("4. Both now fit, but still fail", service, "GetPods", params(Params{}), Params{"Pending": 0, "Statuses.CrashLoopBackOff": 2})
		add("5. Simulate an image error", service, "SetFailure", params(Params{"Deployment": "web", "Failure": "ImagePullBackOff"}), nil)
		add("6. Inspect ImagePullBackOff", service, "GetPods", params(Params{}), Params{"Statuses.ImagePullBackOff": 2, "Ready": 0})
		add("7. Simulate failed readiness", service, "SetFailure", params(Params{"Deployment": "web", "Failure": "ReadinessProbeFailed"}), nil)
		add("8. Inspect pods that are not Ready", service, "GetPods", params(Params{}), Params{"Statuses.ReadinessProbeFailed": 2, "Ready": 0})
		add("9. Fix the injected failure", service, "SetFailure", params(Params{"Deployment": "web", "Failure": ""}), Params{"ReadyReplicas": 2})
		add("10. Clean final diagnosis", service, "Diagnose", params(Params{}), Params{"Healthy": true})
	case "networking":
		conn := params(Params{"FromNamespace": "clients", "FromDeployment": "client", "Service": "web", "Port": 80})
		add("1. Client can reach two endpoints", service, "CheckConnection", conn, Params{"Allowed": true, "ReachableEndpoints": 2})
		add("2. Apply default deny in apps", service, "ApplyNetworkPolicy", params(Params{"Name": "default-deny", "Selector": map[string]string{}, "AllowedNamespaces": []string{}, "AllowedPorts": []int{}}), nil)
		add("3. Verify blocked access", service, "CheckConnection", conn, Params{"Allowed": false, "Reason": "NetworkPolicyDenied"})
		add("4. Allow clients to pod port 8080", service, "ApplyNetworkPolicy", params(Params{"Name": "allow-clients", "Selector": map[string]string{"app": "web"}, "AllowedNamespaces": []string{"clients"}, "AllowedPorts": []int{8080}}), nil)
		add("5. Client access recovered", service, "CheckConnection", conn, Params{"Allowed": true})
		add("6. Declare Ingress shop.invalid", service, "ApplyIngress", params(Params{"Name": "shop", "Host": "shop.invalid", "PathPrefix": "/", "Service": "web", "Port": 80}), nil)
		ingress := Params{"ClusterId": refs["cluster"], "Host": "shop.invalid", "Path": "/orders"}
		add("7. Ingress is not exposed without a controller", service, "CheckIngress", ingress, Params{"Allowed": false, "Reason": "IngressControllerMissing"})
		add("8. Enable the simulated controller", service, "ConfigureIngress", Params{"ClusterId": refs["cluster"], "Enabled": true}, nil)
		add("9. The policy still blocks the controller", service, "CheckIngress", ingress, Params{"Allowed": false, "Reason": "NetworkPolicyDenied"})
		add("10. Allow ingress-system to port 8080", service, "ApplyNetworkPolicy", params(Params{"Name": "allow-ingress", "Selector": map[string]string{"app": "web"}, "AllowedNamespaces": []string{"ingress-system"}, "AllowedPorts": []int{8080}}), nil)
		add("11. Logical public route available", service, "CheckIngress", ingress, Params{"Allowed": true, "ReachableEndpoints": 2})
	case "identity":
		storage := fmt.Sprint(refs["storage"])
		read, resource, docRead, docResource := "s3:GetObject", "arn:aws:s3:::"+storage+"/public/config.json", "dynamodb:GetItem", arn("dynamodb", "table/"+fmt.Sprint(refs["data"]))
		private := "arn:aws:s3:::" + storage + "/private/token.txt"
		target, operation, storageParams := "s3", "GetObject", Params{"Bucket": storage, "Key": "public/config.json"}
		dataTarget, dataOperation, dataParams := "dynamodb", "PutItem", Params{"TableName": refs["data"], "Item": map[string]any{"id": map[string]any{"S": "w-001"}, "status": map[string]any{"S": "processed"}}}
		if spec.provider != "aws" {
			read, _, docRead, _ = cloudPermissionNames(spec.provider)
			resource = "storage/" + storage + "/public/config.json"
			private = "storage/" + storage + "/private/token.txt"
			docResource = "documents/" + fmt.Sprint(refs["data"]) + "/w-001"
			target, operation, storageParams = "storage", "GetObject", Params{"Bucket": storage, "Key": "public/config.json"}
			dataTarget, dataOperation, dataParams = "firestore", "PutDocument", Params{"Collection": refs["data"], "Id": "w-001", "Document": map[string]any{"status": "processed"}}
			if spec.provider == "azure" {
				operation, storageParams = "GetBlob", Params{"Container": storage, "Key": "public/config.json"}
				dataTarget = "cosmos"
			}
		}
		add("1. No binding: access denied", service, "CheckWorkloadAccess", params(Params{"Deployment": "web", "Action": read, "Resource": resource}), Params{"Authorized": false, "Reason": "ServiceAccountUnbound"})
		add("2. Bind the policy to ServiceAccount app-reader", service, "BindIdentity", params(Params{"ServiceAccount": "app-reader", "PolicyId": refs["policy"]}), Params{"Bound": true})
		add("3. Read permission now allows public/", service, "CheckWorkloadAccess", params(Params{"Deployment": "web", "Action": read, "Resource": resource}), Params{"Authorized": true})
		add("4. Read an object through the authorized workload", service, "WorkloadRequest", params(Params{"Deployment": "web", "Service": target, "Operation": operation, "Params": storageParams}), Params{"Authorized": true, "Result.Body": "educational content"})
		add("5. An explicit Deny protects private/", service, "CheckWorkloadAccess", params(Params{"Deployment": "web", "Action": read, "Resource": private}), Params{"Authorized": false, "Decision": "explicitDeny"})
		add("6. Write data through the authorized workload", service, "WorkloadRequest", params(Params{"Deployment": "web", "Service": dataTarget, "Operation": dataOperation, "Params": dataParams}), Params{"Authorized": true})
		add("7. Writing does not grant read permission", service, "CheckWorkloadAccess", params(Params{"Deployment": "web", "Action": docRead, "Resource": docResource}), Params{"Authorized": false, "Decision": "implicitDeny"})
	}
	return steps
}

func cloudFoundationSteps(spec cloudSpec, scenario string, refs map[string]any) []Step {
	steps := []Step{}
	add := func(title, service, action string, p, expected Params) {
		steps = append(steps, Step{Title: title, Service: service, Action: action, Params: p, Expected: expected})
	}
	switch scenario {
	case "network":
		add("1. Stop the VM", spec.compute, "StopVM", Params{"Id": refs["vm"]}, Params{"State": "stopped"})
		add("2. Inspect state", spec.compute, "List", Params{}, nil)
		add("3. Start the VM", spec.compute, "StartVM", Params{"Id": refs["vm"]}, Params{"State": "running"})
		cidr := "10.120.2.0/24"
		if spec.provider == "gcp" {
			cidr = "10.130.2.0/24"
		}
		add("4. Add a non-overlapping data subnet", spec.network, "CreateSubnet", Params{"Name": "data", "NetworkId": refs["network"], "CIDR": cidr}, nil)
		add("5. Inspect the network and both subnets", spec.network, "List", Params{}, nil)
	case "events":
		topic := fmt.Sprint(refs["topic"])
		add("1. Publish to two subscriptions", spec.messages, "Publish", Params{"Topic": topic, "Body": `{"orderId":"o-001"}`}, Params{"DeliveredSubscriptions": 2})
		receive := "Pull"
		if spec.provider == "azure" {
			receive = "ReceiveMessage"
		}
		for _, suffix := range []string{"billing", "shipping"} {
			add("Receive from "+suffix, spec.messages, receive, Params{"Subscription": topic + "-" + suffix}, nil)
		}
		if spec.provider == "azure" {
			add("Also send to a point-to-point queue", spec.messages, "SendMessage", Params{"Queue": topic, "Body": "direct job"}, nil)
			add("Receive with educational PeekLock", spec.messages, "ReceiveMessage", Params{"Queue": topic}, nil)
		}
		add("Inspect backlog and receipts", spec.messages, "List", Params{}, nil)
	case "data":
		add("1. Normalize text with a built-in function", spec.functions, "Invoke", Params{"Id": refs["function"], "Payload": "processed"}, Params{"Result": "PROCESSED"})
		add("2. Manually save the result as a document", spec.documents, "PutDocument", Params{"Collection": refs["collection"], "Id": "order-001", "Document": map[string]any{"status": "PROCESSED"}}, nil)
		field, put, get := "Bucket", "PutObject", "GetObject"
		if spec.provider == "azure" {
			field, put, get = "Container", "PutBlob", "GetBlob"
		}
		add("3. Manually archive JSON", spec.storage, put, Params{field: refs["storage"], "Key": "receipts/order-001.json", "Body": `{"status":"PROCESSED"}`, "ContentType": "application/json"}, nil)
		add("4. Retrieve the document", spec.documents, "GetDocument", Params{"Collection": refs["collection"], "Id": "order-001"}, Params{"Exists": true, "Document.status": "PROCESSED"})
		add("5. Retrieve the file", spec.storage, get, Params{field: refs["storage"], "Key": "receipts/order-001.json"}, Params{"Body": `{"status":"PROCESSED"}`})
	}
	return steps
}

func checkMultiCloudLab(st *State, name string, refs map[string]any) (any, error) {
	spec, scenario, ok := parseCloudLab(name)
	if !ok {
		return nil, missing("Lab", name)
	}
	checks := []map[string]any{}
	add := func(title string, passed bool) {
		checks = append(checks, map[string]any{"title": title, "passed": passed})
	}
	if !strings.HasPrefix(name, spec.managed+"-") {
		cloud := cloudState(st, spec.provider)
		switch scenario {
		case "network":
			network, vm := cloud.Networks[fmt.Sprint(refs["network"])], cloud.VMs[fmt.Sprint(refs["vm"])]
			add("Two subnets created in the network", network != nil && len(network.Subnets) == 2)
			add("VM running in the correct network", vm != nil && vm.State == "running" && vm.NetworkID == fmt.Sprint(refs["network"]))
		case "events":
			topic := fmt.Sprint(refs["topic"])
			for _, suffix := range []string{"billing", "shipping"} {
				sub := cloud.Subscriptions[topic+"-"+suffix]
				received := sub != nil && len(sub.Queue.Messages) > 0 && sub.Queue.Messages[0].Received > 0
				add("Subscription "+suffix+" received its copy", received)
			}
			if spec.provider == "azure" {
				queue := cloud.Queues[topic]
				add("Direct queue received its job", queue != nil && len(queue.Messages) > 0 && queue.Messages[0].Received > 0)
			}
		case "data":
			fn := cloud.Functions[fmt.Sprint(refs["function"])]
			doc := cloud.Collections[fmt.Sprint(refs["collection"])]["order-001"]
			object, exists := cloud.Storage[fmt.Sprint(refs["storage"])]["receipts/order-001.json"]
			add("Function invoked", fn != nil && fn.Invocations > 0)
			add("Normalized document saved", doc != nil && doc["status"] == "PROCESSED")
			add("JSON file persisted", exists && string(object.Data) == `{"status":"PROCESSED"}`)
		default:
			return nil, missing("Scenario", scenario)
		}
	} else {
		c := st.Clusters[fmt.Sprint(refs["cluster"])]
		if c == nil || c.Provider != spec.provider {
			add("Provider cluster available", false)
		} else {
			d := c.Deployments["apps/web"]
			switch scenario {
			case "basics":
				add("Two Ready replicas", d != nil && d.ReadyReplicas == 2)
				for _, key := range []string{"apps/web", "apps/public-web"} {
					service := c.Services[key]
					add("Service "+key+" with two endpoints", service != nil && len(service.Endpoints) == 2)
				}
			case "scaling":
				h, g := c.HPAs["apps/web"], c.NodeGroups["workers"]
				add("HPA configured and final load published", h != nil && h.CPUUtilization != nil && *h.CPUUtilization == 10)
				add("Autoscaler enabled", c.Autoscaler)
				add("Back to two replicas and one node", d != nil && d.ReadyReplicas == 2 && d.Replicas == 2 && g != nil && g.NodeCount == 1)
			case "debugging":
				add("Capacity increased to two nodes", len(c.Nodes) == 2)
				add("Deployment recovered after injected failures", d != nil && d.Generation >= 4 && d.Failure == "" && d.ReadyReplicas == 2)
			case "networking":
				add("Default deny remains declared", c.Policies["apps/default-deny"] != nil)
				add("Clients authorized to access the Service", kubeServiceConnection(c, "clients", "apps", "web", 80)["Allowed"] == true)
				add("Ingress controller and rules available", c.IngressController && c.Ingresses["apps/shop"] != nil && kubeServiceConnection(c, "ingress-system", "apps", "web", 80)["Allowed"] == true)
			case "identity":
				add("Ready workload with a bound SA", d != nil && d.ReadyReplicas == 1 && c.Bindings["apps/app-reader"] == fmt.Sprint(refs["policy"]))
				if spec.provider == "aws" {
					table := st.Tables[fmt.Sprint(refs["data"])]
					add("Workload wrote to DynamoDB", table != nil && len(table.Items) > 0)
				} else {
					doc := cloudState(st, spec.provider).Collections[fmt.Sprint(refs["data"])]["w-001"]
					add("Workload wrote to the collection", doc != nil && doc["status"] == "processed")
				}
			default:
				return nil, missing("Scenario", scenario)
			}
		}
	}
	return map[string]any{"id": name, "checks": checks, "note": "Current educational state; does not validate a real production architecture."}, nil
}
