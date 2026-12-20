package lab

import "strings"

func kubeNetworkAction(st *State, c *KubeCluster, action string, in kubeInput) (any, error) {
	switch action {
	case "ApplyNetworkPolicy":
		if !kubeName.MatchString(in.Name) {
			return nil, invalid("Invalid NetworkPolicy Name")
		}
		for _, namespace := range in.AllowedNamespaces {
			if !kubeName.MatchString(namespace) {
				return nil, invalid("AllowedNamespaces requires DNS names")
			}
		}
		for _, port := range in.AllowedPorts {
			if !bounded(port, 1, 65535) {
				return nil, invalid("AllowedPorts must contain ports 1-65535")
			}
		}
		policy := &KubeNetworkPolicy{Name: in.Name, Namespace: in.Namespace, Selector: in.Selector, AllowedNamespaces: in.AllowedNamespaces, AllowedPorts: in.AllowedPorts}
		if policy.Selector == nil {
			policy.Selector = map[string]string{}
		}
		c.Policies[kubeKey(policy.Namespace, policy.Name)] = policy
		record(st, kubeServiceName(c.Provider), action, c.ID)
		return policy, nil
	case "ApplyIngress":
		service := c.Services[kubeKey(in.Namespace, in.Service)]
		if !kubeName.MatchString(in.Name) || service == nil || !strings.HasSuffix(in.Host, ".invalid") ||
			strings.ContainsAny(in.Host, " /:") || !strings.HasPrefix(in.PathPrefix, "/") || intDefault(in.Port, service.Port) != service.Port {
			return nil, invalid("Ingress requires Name, Host *.invalid, PathPrefix / and an existing Service/Port in its namespace")
		}
		ingress := &KubeIngress{Name: in.Name, Namespace: in.Namespace, Host: in.Host, PathPrefix: in.PathPrefix, Service: in.Service, Port: intDefault(in.Port, service.Port)}
		c.Ingresses[kubeKey(ingress.Namespace, ingress.Name)] = ingress
		record(st, kubeServiceName(c.Provider), action, c.ID)
		return ingress, nil
	case "CheckConnection":
		source := c.Deployments[kubeKey(in.FromNamespace, in.FromDeployment)]
		if source == nil {
			return nil, missing("Source deployment", kubeKey(in.FromNamespace, in.FromDeployment))
		}
		if source.ReadyReplicas == 0 {
			return networkResult(false, "SourceNotReady", 0), nil
		}
		return kubeServiceConnection(c, source.Namespace, in.Namespace, in.Service, intDefault(in.Port, 80)), nil
	case "CheckIngress":
		if in.Host == "" || !strings.HasPrefix(in.Path, "/") {
			return nil, invalid("Host and Path / are required")
		}
		if !c.IngressController {
			return networkResult(false, "IngressControllerMissing", 0), nil
		}
		var selected *KubeIngress
		for _, key := range sortedKeys(c.Ingresses) {
			ingress := c.Ingresses[key]
			prefix := strings.TrimSuffix(ingress.PathPrefix, "/")
			matches := prefix == "" || in.Path == prefix || strings.HasPrefix(in.Path, prefix+"/")
			if ingress.Host == in.Host && matches && (selected == nil || len(ingress.PathPrefix) > len(selected.PathPrefix)) {
				selected = ingress
			}
		}
		if selected == nil {
			return networkResult(false, "NoMatchingIngress", 0), nil
		}
		return kubeServiceConnection(c, "ingress-system", selected.Namespace, selected.Service, selected.Port), nil
	}
	return nil, unsupported(action)
}

func networkResult(allowed bool, reason string, endpoints int) map[string]any {
	return map[string]any{"Allowed": allowed, "Reason": reason, "ReachableEndpoints": endpoints, "Simulated": true,
		"Model": "Only ingress to pods: namespace, selector, targetPort, readiness and additive rules. No traffic, egress, CNI, TLS or SGs."}
}

func kubeServiceConnection(c *KubeCluster, sourceNamespace, namespace, name string, port int) map[string]any {
	service := c.Services[kubeKey(namespace, name)]
	if service == nil {
		return networkResult(false, "ServiceNotFound", 0)
	}
	if port != service.Port {
		return networkResult(false, "ServicePortMismatch", 0)
	}
	if len(service.Endpoints) == 0 {
		return networkResult(false, "NoReadyEndpoints", 0)
	}
	allowed := 0
	for _, pod := range c.Pods {
		if !pod.Ready || pod.Namespace != service.Namespace {
			continue
		}
		d := c.Deployments[kubeKey(pod.Namespace, pod.Deployment)]
		if !selectorMatches(service.Selector, d.Labels) || d.ContainerPort != service.TargetPort {
			continue
		}
		isolated, permitted := false, false
		for _, policy := range c.Policies {
			if policy.Namespace != d.Namespace || !selectorMatches(policy.Selector, d.Labels) {
				continue
			}
			isolated = true
			for _, namespace := range policy.AllowedNamespaces {
				if namespace != sourceNamespace {
					continue
				}
				for _, allowedPort := range policy.AllowedPorts {
					if allowedPort == service.TargetPort {
						permitted = true
					}
				}
			}
		}
		if !isolated || permitted {
			allowed++
		}
	}
	if allowed == 0 {
		return networkResult(false, "NetworkPolicyDenied", 0)
	}
	return networkResult(true, "ReadyEndpointsAllowed", allowed)
}
