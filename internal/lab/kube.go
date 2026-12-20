package lab

import (
	"fmt"
	"math"
	"regexp"
	"sort"
)

type KubeCluster struct {
	ID                            string `json:"Id"`
	Name, Provider, NetworkID     string
	SubnetIDs                     []string
	NodeGroups                    map[string]*KubeNodeGroup
	Deployments                   map[string]*KubeDeployment
	Services                      map[string]*KubeService
	Ingresses                     map[string]*KubeIngress
	Policies                      map[string]*KubeNetworkPolicy
	HPAs                          map[string]*KubeHPA
	Bindings                      map[string]string
	Nodes                         []KubeNode
	Pods                          []KubePod
	Autoscaler, IngressController bool
}
type KubeNodeGroup struct {
	Name                                                        string
	NodeCount, MinSize, MaxSize, CPUPerNode, MemoryMiB, MaxPods int
}
type KubeNode struct {
	Name, Group                                                           string
	CPU, MemoryMiB, MaxPods, AllocatedCPU, AllocatedMemory, AllocatedPods int
}
type KubeDeployment struct {
	Name, Namespace, Image, ServiceAccount, Failure                           string
	Labels                                                                    map[string]string
	Replicas, CPURequest, MemoryMiB, ContainerPort, Generation, ReadyReplicas int
}
type KubePod struct {
	Name, Namespace, Deployment, Node, Status, Reason string
	Ready                                             bool
}
type KubeService struct {
	Name, Namespace, Type, Address string
	Selector                       map[string]string
	Port, TargetPort               int
	Endpoints                      []string
}
type KubeIngress struct {
	Name, Namespace, Host, PathPrefix, Service string
	Port                                       int
}
type KubeNetworkPolicy struct {
	Name, Namespace   string
	Selector          map[string]string
	AllowedNamespaces []string
	AllowedPorts      []int
}
type KubeHPA struct {
	Name, Namespace, Deployment         string
	MinReplicas, MaxReplicas, TargetCPU int
	CPUUtilization                      *int
}
type kubeInput struct {
	ClusterId, Name, NetworkId                                           string
	SubnetIds                                                            []string
	NodeGroup, Namespace, Deployment, Image, ServiceAccount, Failure     string
	NodeCount, MinSize, MaxSize, CPUPerNode, MemoryMiB, MaxPods          *int
	Replicas, CPURequest, ContainerPort, Port, TargetPort                *int
	Labels, Selector                                                     map[string]string
	Type, Service, Host, PathPrefix, Path, FromNamespace, FromDeployment string
	MinReplicas, MaxReplicas, TargetCPU, CPUUtilization                  *int
	Enabled                                                              *bool
	AllowedNamespaces                                                    []string
	AllowedPorts                                                         []int
	PolicyId, Action, Resource, Operation                                string
	Params                                                               Params
}

var kubeName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func intDefault(n *int, fallback int) int {
	if n == nil {
		return fallback
	}
	return *n
}
func bounded(n, min, max int) bool { return n >= min && n <= max }
func nsName(namespace string) string {
	if namespace == "" {
		return "default"
	}
	return namespace
}
func kubeKey(namespace, name string) string { return nsName(namespace) + "/" + name }
func sortedKeys[T any](m map[string]T) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
func kubeServiceName(provider string) string {
	return map[string]string{"aws": "eks", "azure": "azure.aks", "gcp": "gcp.gke"}[provider]
}

func kubeAction(st *State, provider, action string, p Params) (any, error) {
	fields := map[string][]string{
		"CreateCluster": {"Name", "NetworkId", "SubnetIds"}, "List": {}, "DescribeCluster": {"ClusterId"},
		"CreateNodeGroup": {"ClusterId", "Name", "NodeCount", "MinSize", "MaxSize", "CPUPerNode", "MemoryMiB", "MaxPods"},
		"ScaleNodeGroup":  {"ClusterId", "NodeGroup", "NodeCount"},
		"ApplyDeployment": {"ClusterId", "Name", "Namespace", "Replicas", "CPURequest", "MemoryMiB", "ContainerPort", "Labels", "Image", "ServiceAccount", "Failure"},
		"SetFailure":      {"ClusterId", "Namespace", "Deployment", "Failure"},
		"GetPods":         {"ClusterId", "Namespace"}, "Diagnose": {"ClusterId", "Namespace"},
		"ApplyService": {"ClusterId", "Name", "Namespace", "Selector", "Port", "TargetPort", "Type"},
		"ApplyHPA":     {"ClusterId", "Name", "Namespace", "Deployment", "MinReplicas", "MaxReplicas", "TargetCPU"},
		"SetLoad":      {"ClusterId", "Name", "Namespace", "CPUUtilization"}, "RunHPA": {"ClusterId", "Name", "Namespace"},
		"ConfigureAutoscaler": {"ClusterId", "Enabled"}, "RunAutoscaler": {"ClusterId"},
		"ApplyNetworkPolicy":  {"ClusterId", "Name", "Namespace", "Selector", "AllowedNamespaces", "AllowedPorts"},
		"ConfigureIngress":    {"ClusterId", "Enabled"},
		"ApplyIngress":        {"ClusterId", "Name", "Namespace", "Host", "PathPrefix", "Service", "Port"},
		"CheckIngress":        {"ClusterId", "Host", "Path"},
		"CheckConnection":     {"ClusterId", "FromNamespace", "FromDeployment", "Namespace", "Service", "Port"},
		"BindIdentity":        {"ClusterId", "Namespace", "ServiceAccount", "PolicyId"},
		"CheckWorkloadAccess": {"ClusterId", "Namespace", "Deployment", "Action", "Resource"},
		"WorkloadRequest":     {"ClusterId", "Namespace", "Deployment", "Service", "Operation", "Params"},
	}
	keys, ok := fields[action]
	if !ok {
		return nil, unsupported(kubeServiceName(provider) + "/" + action)
	}
	if err := only(p, keys...); err != nil {
		return nil, err
	}
	var in kubeInput
	if err := decodeParams(p, &in); err != nil {
		return nil, err
	}
	if action == "List" {
		clusters := map[string]*KubeCluster{}
		for key, c := range st.Clusters {
			if c.Provider == provider {
				clusters[key] = c
			}
		}
		return map[string]any{"Clusters": clusters}, nil
	}
	if action == "CreateCluster" {
		return createKubeCluster(st, provider, in)
	}
	c := st.Clusters[in.ClusterId]
	if c == nil || c.Provider != provider {
		return nil, missing("Cluster for "+provider, in.ClusterId)
	}
	in.Namespace = nsName(in.Namespace)
	if !kubeName.MatchString(in.Namespace) {
		return nil, invalid("Namespace must be a DNS name of up to 63 characters")
	}
	changed := true
	var out any
	switch action {
	case "DescribeCluster":
		return c, nil
	case "GetPods":
		pods := []KubePod{}
		statuses := map[string]int{}
		ready, pending := 0, 0
		for _, pod := range c.Pods {
			if text(p, "Namespace") == "" || pod.Namespace == in.Namespace {
				pods = append(pods, pod)
				statuses[pod.Status]++
				if pod.Ready {
					ready++
				}
				if pod.Status == "Pending" {
					pending++
				}
			}
		}
		return map[string]any{"Pods": pods, "Count": len(pods), "Ready": ready, "Pending": pending, "Statuses": statuses, "Simulated": true}, nil
	case "Diagnose":
		return diagnoseKube(c, text(p, "Namespace")), nil
	case "CreateNodeGroup":
		group := &KubeNodeGroup{Name: in.Name, NodeCount: intDefault(in.NodeCount, 1), MinSize: intDefault(in.MinSize, 0), MaxSize: intDefault(in.MaxSize, 5),
			CPUPerNode: intDefault(in.CPUPerNode, 2000), MemoryMiB: intDefault(in.MemoryMiB, 4096), MaxPods: intDefault(in.MaxPods, 20)}
		if !kubeName.MatchString(group.Name) || !bounded(group.MinSize, 0, 10) || !bounded(group.MaxSize, group.MinSize, 10) ||
			!bounded(group.NodeCount, group.MinSize, group.MaxSize) || !bounded(group.CPUPerNode, 100, 32000) ||
			!bounded(group.MemoryMiB, 128, 131072) || !bounded(group.MaxPods, 1, 100) {
			return nil, invalid("Node group: nodes/min/max 0-10, CPU 100-32000m, memory 128-131072 MiB, MaxPods 1-100")
		}
		if c.NodeGroups[group.Name] != nil || len(c.NodeGroups) >= 8 {
			return nil, invalid("Node group already exists or the limit of 8 has been reached")
		}
		c.NodeGroups[group.Name] = group
		reconcileKube(c)
		out = group
	case "ScaleNodeGroup":
		group := c.NodeGroups[in.NodeGroup]
		if group == nil {
			return nil, missing("Node group", in.NodeGroup)
		}
		count := intDefault(in.NodeCount, -1)
		if !bounded(count, group.MinSize, group.MaxSize) {
			return nil, invalid("NodeCount is outside MinSize/MaxSize")
		}
		group.NodeCount = count
		reconcileKube(c)
		out = c
	case "ApplyDeployment":
		d := &KubeDeployment{Name: in.Name, Namespace: in.Namespace, Image: in.Image, ServiceAccount: in.ServiceAccount, Labels: in.Labels, Failure: in.Failure,
			Replicas: intDefault(in.Replicas, 1), CPURequest: intDefault(in.CPURequest, 500), MemoryMiB: intDefault(in.MemoryMiB, 128), ContainerPort: intDefault(in.ContainerPort, 8080), Generation: 1}
		if d.ServiceAccount == "" {
			d.ServiceAccount = "default"
		}
		if d.Labels == nil {
			d.Labels = map[string]string{"app": d.Name}
		}
		if !kubeName.MatchString(d.Name) || !kubeName.MatchString(d.ServiceAccount) || d.Image == "" || len(d.Image) > 256 ||
			!bounded(d.Replicas, 0, 20) || !bounded(d.CPURequest, 1, 64000) || !bounded(d.MemoryMiB, 1, 262144) || !bounded(d.ContainerPort, 1, 65535) || !validKubeFailure(d.Failure) {
			return nil, invalid("Invalid Deployment: DNS name/SA, Image, replicas 0-20, CPU 1-64000m, memory 1-262144 MiB and port 1-65535")
		}
		key := kubeKey(d.Namespace, d.Name)
		if old := c.Deployments[key]; old != nil {
			d.Generation = old.Generation + 1
		} else if len(c.Deployments) >= 20 {
			return nil, invalid("Limit of 20 deployments per cluster")
		}
		c.Deployments[key] = d
		reconcileKube(c)
		out = d
	case "SetFailure":
		d := c.Deployments[kubeKey(in.Namespace, in.Deployment)]
		if d == nil {
			return nil, missing("Deployment", in.Deployment)
		}
		if !validKubeFailure(in.Failure) {
			return nil, invalid("Failure must be empty, CrashLoopBackOff, ImagePullBackOff or ReadinessProbeFailed")
		}
		d.Failure = in.Failure
		d.Generation++
		reconcileKube(c)
		out = d
	case "ApplyService":
		s := &KubeService{Name: in.Name, Namespace: in.Namespace, Selector: in.Selector, Port: intDefault(in.Port, 80), TargetPort: intDefault(in.TargetPort, 8080), Type: in.Type}
		if s.Type == "" {
			s.Type = "ClusterIP"
		}
		if !kubeName.MatchString(s.Name) || len(s.Selector) == 0 || !bounded(s.Port, 1, 65535) || !bounded(s.TargetPort, 1, 65535) || (s.Type != "ClusterIP" && s.Type != "LoadBalancer") {
			return nil, invalid("Service requires Name, Selector, valid ports and Type ClusterIP/LoadBalancer")
		}
		if s.Type == "LoadBalancer" {
			s.Address = s.Name + "." + c.ID + ".invalid"
		}
		c.Services[kubeKey(s.Namespace, s.Name)] = s
		reconcileKube(c)
		out = s
	case "ApplyHPA":
		h := &KubeHPA{Name: in.Name, Namespace: in.Namespace, Deployment: in.Deployment, MinReplicas: intDefault(in.MinReplicas, 1), MaxReplicas: intDefault(in.MaxReplicas, 10), TargetCPU: intDefault(in.TargetCPU, 50)}
		if !kubeName.MatchString(h.Name) || !bounded(h.MinReplicas, 1, 20) || !bounded(h.MaxReplicas, h.MinReplicas, 20) || !bounded(h.TargetCPU, 1, 100) || c.Deployments[kubeKey(h.Namespace, h.Deployment)] == nil {
			return nil, invalid("HPA requires an existing deployment, replicas 1-20 and TargetCPU 1-100")
		}
		for key, existing := range c.HPAs {
			if key != kubeKey(h.Namespace, h.Name) && existing.Namespace == h.Namespace && existing.Deployment == h.Deployment {
				return nil, invalid("The deployment already has another HPA")
			}
		}
		c.HPAs[kubeKey(h.Namespace, h.Name)] = h
		out = h
	case "SetLoad", "RunHPA":
		h := c.HPAs[kubeKey(in.Namespace, in.Name)]
		if h == nil {
			return nil, missing("HPA", in.Name)
		}
		if action == "SetLoad" {
			if in.CPUUtilization == nil || !bounded(*in.CPUUtilization, 0, 1000) {
				return nil, invalid("CPUUtilization is required, between 0 and 1000 percent of the request")
			}
			h.CPUUtilization = in.CPUUtilization
			out = h
		} else {
			d := c.Deployments[kubeKey(h.Namespace, h.Deployment)]
			if h.CPUUtilization == nil {
				return nil, invalid("Publish a measurement with SetLoad first")
			}
			if d.ReadyReplicas == 0 {
				return map[string]any{"Scaled": false, "Reason": "NoReadyMetrics", "Simulated": true}, nil
			}
			previous := d.Replicas
			raw := int(math.Ceil(float64(previous) * float64(*h.CPUUtilization) / float64(h.TargetCPU)))
			d.Replicas = max(h.MinReplicas, min(h.MaxReplicas, raw))
			reconcileKube(c)
			out = map[string]any{"PreviousReplicas": previous, "DesiredReplicas": d.Replicas, "ReadyReplicas": d.ReadyReplicas, "Limited": raw != d.Replicas, "Simulated": true}
		}
	case "ConfigureAutoscaler", "ConfigureIngress":
		if in.Enabled == nil {
			return nil, invalid("A boolean Enabled value is required")
		}
		if action == "ConfigureAutoscaler" {
			c.Autoscaler = *in.Enabled
		} else {
			c.IngressController = *in.Enabled
		}
		out = map[string]any{"Enabled": *in.Enabled, "Simulated": true}
	case "RunAutoscaler":
		out = runKubeAutoscaler(c)
	case "ApplyNetworkPolicy", "ApplyIngress", "CheckConnection", "CheckIngress":
		return kubeNetworkAction(st, c, action, in)
	case "BindIdentity", "CheckWorkloadAccess", "WorkloadRequest":
		return kubeIdentityAction(st, c, action, in)
	default:
		changed = false
	}
	if !changed {
		return nil, unsupported(action)
	}
	record(st, kubeServiceName(provider), action, map[string]any{"Cluster": c.ID, "Namespace": in.Namespace, "Name": in.Name})
	return out, nil
}

func createKubeCluster(st *State, provider string, in kubeInput) (any, error) {
	if !kubeName.MatchString(in.Name) {
		return nil, invalid("Cluster Name must be a DNS name of up to 63 characters")
	}
	for _, existing := range st.Clusters {
		if existing.Provider == provider && existing.Name == in.Name {
			return nil, &APIError{"ResourceConflict", "Cluster already exists: " + in.Name, 409}
		}
	}
	if len(in.SubnetIds) == 0 || (provider == "aws" && len(in.SubnetIds) < 2) {
		return nil, invalid("AWS requires at least two subnets; AKS/GKE require at least one")
	}
	seen := map[string]bool{}
	for _, subnetID := range in.SubnetIds {
		if seen[subnetID] {
			return nil, invalid("SubnetIds must contain distinct subnets")
		}
		seen[subnetID] = true
		if provider == "aws" {
			subnet := resources(st, "vpc")[subnetID]
			if subnet == nil || subnet["Kind"] != "Subnet" {
				return nil, missing("AWS subnet", subnetID)
			}
			if in.NetworkId == "" {
				in.NetworkId = fmt.Sprint(subnet["VpcId"])
			}
			if subnet["VpcId"] != in.NetworkId {
				return nil, invalid("All subnets must belong to the same VPC")
			}
		} else {
			n := cloudState(st, provider).Networks[in.NetworkId]
			if n == nil || n.Subnets[subnetID] == nil {
				return nil, invalid("NetworkId/SubnetIds do not match the provider")
			}
		}
	}
	c := &KubeCluster{ID: id("cluster-"), Name: in.Name, Provider: provider, NetworkID: in.NetworkId, SubnetIDs: in.SubnetIds,
		NodeGroups: map[string]*KubeNodeGroup{}, Deployments: map[string]*KubeDeployment{}, Services: map[string]*KubeService{},
		Ingresses: map[string]*KubeIngress{}, Policies: map[string]*KubeNetworkPolicy{}, HPAs: map[string]*KubeHPA{}, Bindings: map[string]string{},
		Nodes: []KubeNode{}, Pods: []KubePod{}}
	if st.Clusters == nil {
		st.Clusters = map[string]*KubeCluster{}
	}
	st.Clusters[c.ID] = c
	record(st, kubeServiceName(provider), "CreateCluster", c.ID)
	return c, nil
}

func validKubeFailure(failure string) bool {
	return failure == "" || failure == "CrashLoopBackOff" || failure == "ImagePullBackOff" || failure == "ReadinessProbeFailed"
}
func selectorMatches(selector, labels map[string]string) bool {
	for key, value := range selector {
		actual, exists := labels[key]
		if !exists || value != actual {
			return false
		}
	}
	return true
}

// A synchronous, deterministic first-fit scheduler: requests reserve capacity even for unhealthy pods.
func reconcileKube(c *KubeCluster) {
	c.Nodes = []KubeNode{}
	c.Pods = []KubePod{}
	for _, key := range sortedKeys(c.NodeGroups) {
		g := c.NodeGroups[key]
		for i := 0; i < g.NodeCount; i++ {
			c.Nodes = append(c.Nodes, KubeNode{Name: fmt.Sprintf("%s-%d", g.Name, i+1), Group: g.Name, CPU: g.CPUPerNode, MemoryMiB: g.MemoryMiB, MaxPods: g.MaxPods})
		}
	}
	for _, key := range sortedKeys(c.Deployments) {
		d := c.Deployments[key]
		d.ReadyReplicas = 0
		for i := 0; i < d.Replicas; i++ {
			pod := KubePod{Name: fmt.Sprintf("%s-%d-%d", d.Name, d.Generation, i+1), Namespace: d.Namespace, Deployment: d.Name, Status: "Pending", Reason: "NoNodes"}
			for j := range c.Nodes {
				node := &c.Nodes[j]
				switch {
				case node.AllocatedCPU+d.CPURequest > node.CPU:
					pod.Reason = "InsufficientCPU"
					continue
				case node.AllocatedMemory+d.MemoryMiB > node.MemoryMiB:
					pod.Reason = "InsufficientMemory"
					continue
				case node.AllocatedPods >= node.MaxPods:
					pod.Reason = "TooManyPods"
					continue
				}
				node.AllocatedCPU += d.CPURequest
				node.AllocatedMemory += d.MemoryMiB
				node.AllocatedPods++
				pod.Node = node.Name
				pod.Status = "Running"
				pod.Reason = "Scheduled"
				pod.Ready = true
				if d.Failure != "" {
					pod.Status = d.Failure
					pod.Reason = d.Failure
					pod.Ready = false
				}
				break
			}
			if pod.Ready {
				d.ReadyReplicas++
			}
			c.Pods = append(c.Pods, pod)
		}
	}
	for _, service := range c.Services {
		service.Endpoints = []string{}
		for _, pod := range c.Pods {
			if !pod.Ready || pod.Namespace != service.Namespace {
				continue
			}
			d := c.Deployments[kubeKey(pod.Namespace, pod.Deployment)]
			if d.ContainerPort == service.TargetPort && selectorMatches(service.Selector, d.Labels) {
				service.Endpoints = append(service.Endpoints, pod.Name)
			}
		}
	}
}

func runKubeAutoscaler(c *KubeCluster) any {
	if !c.Autoscaler {
		return map[string]any{"Scaled": false, "AddedNodes": 0, "Reason": "AutoscalerDisabled", "Simulated": true}
	}
	added := 0
	for {
		progress := false
		for _, pod := range c.Pods {
			if pod.Status != "Pending" {
				continue
			}
			d := c.Deployments[kubeKey(pod.Namespace, pod.Deployment)]
			for _, key := range sortedKeys(c.NodeGroups) {
				g := c.NodeGroups[key]
				if g.NodeCount < g.MaxSize && d.CPURequest <= g.CPUPerNode && d.MemoryMiB <= g.MemoryMiB {
					g.NodeCount++
					added++
					progress = true
					break
				}
			}
			if progress {
				break
			}
		}
		if !progress {
			break
		}
		reconcileKube(c)
	}
	pending := 0
	for _, p := range c.Pods {
		if p.Status == "Pending" {
			pending++
		}
	}
	return map[string]any{"Scaled": added > 0, "AddedNodes": added, "PendingPods": pending, "Reason": map[bool]string{true: "CapacityOrPodSizeLimit", false: "NoPendingPods"}[pending > 0], "Simulated": true}
}

func diagnoseKube(c *KubeCluster, namespace string) any {
	findings := []map[string]string{}
	advice := map[string]string{
		"NoNodes":              "Create a node group or increase NodeCount.",
		"InsufficientCPU":      "Compare CPURequest in millicores with free capacity; add nodes or reduce requests.",
		"InsufficientMemory":   "Compare MemoryMiB with free memory per node; check fragmentation.",
		"TooManyPods":          "Check the node group's MaxPods.",
		"CrashLoopBackOff":     "Injected failure: check configuration and fix it with an empty SetFailure.",
		"ImagePullBackOff":     "Injected failure: in real Kubernetes, check the image and registry credentials.",
		"ReadinessProbeFailed": "Injected failure: a pod that is not Ready is not a usable Service endpoint.",
	}
	for _, pod := range c.Pods {
		if (namespace == "" || pod.Namespace == namespace) && !pod.Ready {
			findings = append(findings, map[string]string{"Pod": kubeKey(pod.Namespace, pod.Name), "Reason": pod.Reason, "Suggestion": advice[pod.Reason]})
		}
	}
	for _, service := range c.Services {
		if (namespace == "" || service.Namespace == namespace) && len(service.Endpoints) == 0 {
			findings = append(findings, map[string]string{"Service": kubeKey(service.Namespace, service.Name), "Reason": "NoReadyEndpoints", "Suggestion": "Check the deployment's namespace, Selector, TargetPort and readiness."})
		}
	}
	return map[string]any{"Findings": findings, "Healthy": len(findings) == 0, "Simulated": true}
}
