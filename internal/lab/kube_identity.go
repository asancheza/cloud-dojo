package lab

import "fmt"

func kubeIdentityAction(st *State, c *KubeCluster, action string, in kubeInput) (any, error) {
	if action == "BindIdentity" {
		if !kubeName.MatchString(in.ServiceAccount) {
			return nil, invalid("ServiceAccount must be a DNS name")
		}
		if c.Provider == "aws" {
			if _, err := getResource(st, "iam", in.PolicyId); err != nil {
				return nil, err
			}
		} else if cloudState(st, c.Provider).Roles[in.PolicyId] == nil {
			return nil, missing("Provider role", in.PolicyId)
		}
		c.Bindings[kubeKey(in.Namespace, in.ServiceAccount)] = in.PolicyId
		record(st, kubeServiceName(c.Provider), action, map[string]string{"Cluster": c.ID, "ServiceAccount": kubeKey(in.Namespace, in.ServiceAccount)})
		return map[string]any{"Bound": true, "PolicyId": in.PolicyId, "Simulated": true}, nil
	}
	d := c.Deployments[kubeKey(in.Namespace, in.Deployment)]
	if d == nil {
		return nil, missing("Deployment", in.Deployment)
	}
	requestAction, resource := in.Action, in.Resource
	if action == "WorkloadRequest" {
		var err error
		requestAction, resource, err = workloadPermission(c.Provider, in.Service, in.Operation, in.Params)
		if err != nil {
			return nil, err
		}
	} else if requestAction == "" || resource == "" {
		return nil, invalid("Action and Resource are required")
	}
	decision, reason := "implicitDeny", "ServiceAccountUnbound"
	if d.ReadyReplicas == 0 {
		reason = "WorkloadNotReady"
	} else if policyID := c.Bindings[kubeKey(d.Namespace, d.ServiceAccount)]; policyID != "" {
		if c.Provider == "aws" {
			out, err := learningAction(st, "iam", "Simulate", Params{"Id": policyID, "Action": requestAction, "Resource": resource})
			if err != nil {
				return nil, err
			}
			decision = fmt.Sprint(out.(map[string]any)["Decision"])
		} else {
			role := cloudState(st, c.Provider).Roles[policyID]
			if role == nil {
				return nil, missing("Bound role", policyID)
			}
			decision = policyDecision(role.Statements, requestAction, resource)
		}
		reason = "LocalPolicyEvaluation"
	}
	result := map[string]any{"Authorized": decision == "allowed", "Decision": decision, "Reason": reason, "Action": requestAction, "Resource": resource, "Simulated": true}
	if action == "CheckWorkloadAccess" {
		return result, nil
	}
	if decision != "allowed" {
		return nil, &APIError{"AccessDenied", reason + ": " + decision + " for " + requestAction + " " + resource, 403}
	}
	target := in.Service
	if c.Provider != "aws" {
		target = c.Provider + "." + target
	}
	out, err := execute(st, target, in.Operation, in.Params, "")
	if err != nil {
		return nil, err
	}
	if o, ok := out.(Object); ok {
		out = map[string]any{"Body": string(o.Data), "ETag": o.ETag, "ContentType": o.ContentType}
	}
	result["Result"] = out
	record(st, kubeServiceName(c.Provider), "WorkloadRequest", map[string]string{"Cluster": c.ID, "Deployment": kubeKey(d.Namespace, d.Name), "Action": requestAction, "Resource": resource})
	return result, nil
}

func workloadPermission(provider, service, operation string, p Params) (string, string, error) {
	if provider == "aws" {
		switch service + "/" + operation {
		case "s3/GetObject", "s3/PutObject":
			if text(p, "Bucket") == "" || text(p, "Key") == "" {
				return "", "", invalid("Bucket and Key are required")
			}
			return "s3:" + operation, "arn:aws:s3:::" + text(p, "Bucket") + "/" + text(p, "Key"), nil
		case "dynamodb/GetItem", "dynamodb/PutItem":
			if text(p, "TableName") == "" {
				return "", "", invalid("TableName is required")
			}
			return "dynamodb:" + operation, arn("dynamodb", "table/"+text(p, "TableName")), nil
		}
	} else {
		storageRead, storageWrite, docRead, docWrite := cloudPermissionNames(provider)
		name := text(p, "Bucket")
		if provider == "azure" {
			name = text(p, "Container")
		}
		switch service + "/" + operation {
		case "storage/GetBlob", "storage/GetObject":
			if (provider == "azure" && operation != "GetBlob") || (provider == "gcp" && operation != "GetObject") {
				break
			}
			if name == "" || text(p, "Key") == "" {
				return "", "", invalid("Bucket/Container and Key are required")
			}
			return storageRead, "storage/" + name + "/" + text(p, "Key"), nil
		case "storage/PutBlob", "storage/PutObject":
			if (provider == "azure" && operation != "PutBlob") || (provider == "gcp" && operation != "PutObject") {
				break
			}
			if name == "" || text(p, "Key") == "" {
				return "", "", invalid("Bucket/Container and Key are required")
			}
			return storageWrite, "storage/" + name + "/" + text(p, "Key"), nil
		case "cosmos/GetDocument", "firestore/GetDocument":
			if (provider == "azure" && service != "cosmos") || (provider == "gcp" && service != "firestore") {
				break
			}
			if text(p, "Collection") == "" || text(p, "Id") == "" {
				return "", "", invalid("Collection and Id are required")
			}
			return docRead, "documents/" + text(p, "Collection") + "/" + text(p, "Id"), nil
		case "cosmos/PutDocument", "firestore/PutDocument":
			if (provider == "azure" && service != "cosmos") || (provider == "gcp" && service != "firestore") {
				break
			}
			if text(p, "Collection") == "" || text(p, "Id") == "" {
				return "", "", invalid("Collection and Id are required")
			}
			return docWrite, "documents/" + text(p, "Collection") + "/" + text(p, "Id"), nil
		}
	}
	return "", "", unsupported("Workload operation: " + provider + "/" + service + "/" + operation)
}

func cloudPermissionNames(provider string) (read, write, docRead, docWrite string) {
	if provider == "azure" {
		return "Microsoft.Storage/storageAccounts/blobServices/containers/blobs/read",
			"Microsoft.Storage/storageAccounts/blobServices/containers/blobs/write",
			"Microsoft.DocumentDB/databaseAccounts/sqlDatabases/containers/items/read",
			"Microsoft.DocumentDB/databaseAccounts/sqlDatabases/containers/items/create"
	}
	return "storage.objects.get", "storage.objects.create", "datastore.entities.get", "datastore.entities.create"
}
