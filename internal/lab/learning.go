package lab

import (
	"encoding/json"
	"fmt"
	"math"
	"net/netip"
	"path"
	"strings"
	"time"
)

func resources(st *State, service string) map[string]map[string]any {
	if st.Resources[service] == nil {
		st.Resources[service] = map[string]map[string]any{}
	}
	return st.Resources[service]
}

func getResource(st *State, service, name string) (map[string]any, error) {
	r, ok := resources(st, service)[name]
	if !ok {
		return nil, missing(service, name)
	}
	return r, nil
}

func learningAction(st *State, service, action string, p Params) (any, error) {
	if action == "List" {
		switch service {
		case "vpc", "ec2", "rds", "lambda", "iam", "eventbridge":
			return resources(st, service), nil
		}
	}
	if service == "cloudwatch" {
		switch action {
		case "Logs":
			events := []map[string]any{}
			for _, event := range st.Events {
				service := fmt.Sprint(event["service"])
				if !strings.HasPrefix(service, "azure.") && !strings.HasPrefix(service, "gcp.") {
					events = append(events, event)
				}
			}
			return map[string]any{"Events": events, "Retention": "AWS, within the latest 200 global events"}, nil
		case "Metrics":
			return map[string]any{
				"Buckets": len(st.Buckets), "Queues": len(st.Queues), "Topics": len(st.Topics),
				"Tables": len(st.Tables), "RecordedEvents": len(st.Events),
				"CustomMetrics": resources(st, "cloudwatch"),
			}, nil
		case "PutMetric":
			name := text(p, "Name")
			value, ok := p["Value"].(float64)
			if name == "" || !ok || math.IsNaN(value) || math.IsInf(value, 0) {
				return nil, invalid("Name and a numeric Value are required")
			}
			metric := map[string]any{"Value": value, "Unit": text(p, "Unit"), "Timestamp": time.Now().UTC()}
			resources(st, service)[name] = metric
			return metric, nil
		}
	}
	switch service + "/" + action {
	case "vpc/CreateVPC":
		cidr, err := netip.ParsePrefix(text(p, "CIDR"))
		if err != nil || !cidr.Addr().Is4() || cidr.Bits() < 16 || cidr.Bits() > 28 {
			return nil, invalid("CIDR must be IPv4 between /16 and /28")
		}
		return createResource(st, service, "vpc-", p, Params{"Kind": "VPC", "CIDR": cidr.Masked().String(), "State": "available"})
	case "vpc/CreateSubnet":
		vpc, err := getResource(st, "vpc", text(p, "VpcId"))
		if err != nil || vpc["Kind"] != "VPC" {
			return nil, invalid("VpcId must reference an existing VPC")
		}
		parent, _ := netip.ParsePrefix(text(Params(vpc), "CIDR"))
		cidr, err := netip.ParsePrefix(text(p, "CIDR"))
		if err != nil || !cidr.Addr().Is4() || cidr.Bits() < parent.Bits() || cidr.Bits() > 28 || !parent.Contains(cidr.Masked().Addr()) {
			return nil, invalid("The subnet must be contained in the VPC and no smaller than /28")
		}
		cidr = cidr.Masked()
		for _, subnet := range resources(st, "vpc") {
			if subnet["Kind"] == "Subnet" && subnet["VpcId"] == p["VpcId"] {
				existing, _ := netip.ParsePrefix(text(Params(subnet), "CIDR"))
				if existing.Overlaps(cidr) {
					return nil, invalid("The subnet overlaps an existing subnet")
				}
			}
		}
		if text(p, "Access") != "public" && text(p, "Access") != "private" {
			return nil, invalid("Access must be public or private (educational classification; does not route traffic)")
		}
		return createResource(st, service, "subnet-", p, Params{"Kind": "Subnet", "CIDR": cidr.String(), "VpcId": p["VpcId"], "Access": p["Access"]})
	case "ec2/RunInstance":
		subnet, err := getResource(st, "vpc", text(p, "SubnetId"))
		if err != nil || subnet["Kind"] != "Subnet" {
			return nil, invalid("SubnetId must reference a subnet")
		}
		typ := text(p, "InstanceType")
		if typ != "t3.micro" && typ != "t3.small" && typ != "t3.medium" {
			return nil, invalid("InstanceType must be t3.micro, t3.small or t3.medium")
		}
		return createResource(st, service, "i-", p, Params{"State": "running", "SubnetId": p["SubnetId"], "InstanceType": typ, "VpcId": subnet["VpcId"]})
	case "ec2/StartInstance", "ec2/StopInstance", "ec2/TerminateInstance":
		instance, err := getResource(st, service, text(p, "Id"))
		if err != nil {
			return nil, err
		}
		if instance["State"] == "terminated" {
			return nil, invalid("A terminated instance cannot be reused")
		}
		state := map[string]string{"StartInstance": "running", "StopInstance": "stopped", "TerminateInstance": "terminated"}[action]
		instance["State"] = state
		record(st, service, action, p["Id"])
		return instance, nil
	case "rds/CreateDatabase":
		subnet, err := getResource(st, "vpc", text(p, "SubnetId"))
		if err != nil || subnet["Kind"] != "Subnet" {
			return nil, invalid("SubnetId must reference a subnet")
		}
		if text(p, "Engine") != "postgres" && text(p, "Engine") != "mysql" {
			return nil, invalid("Engine must be postgres or mysql")
		}
		return createResource(st, service, "db-", p, Params{
			"Engine": p["Engine"], "SubnetId": p["SubnetId"], "VpcId": subnet["VpcId"],
			"State": "available", "Rows": []any{}, "Simulated": true,
		})
	case "rds/InsertRow", "rds/SelectRows":
		db, err := getResource(st, service, text(p, "Id"))
		if err != nil {
			return nil, err
		}
		if action == "InsertRow" {
			row := obj(p, "Row")
			if len(row) == 0 {
				return nil, invalid("Row must be a non-empty JSON object")
			}
			db["Rows"] = append(db["Rows"].([]any), map[string]any(row))
			record(st, service, action, p["Id"])
		}
		return map[string]any{"Rows": db["Rows"], "Note": "Educational collection; not SQL or a MySQL/PostgreSQL engine"}, nil
	case "rds/CheckConnection":
		db, err := getResource(st, service, text(p, "DatabaseId"))
		if err != nil {
			return nil, err
		}
		instance, err := getResource(st, "ec2", text(p, "InstanceId"))
		if err != nil {
			return nil, err
		}
		allowed := instance["State"] == "running" && instance["VpcId"] == db["VpcId"]
		return map[string]any{"Reachable": allowed, "Model": "Only checks a shared VPC and a running instance; does not simulate routes, ports, SGs or NACLs"}, nil
	case "lambda/CreateFunction":
		handler := text(p, "Handler")
		if handler != "echo" && handler != "uppercase" && handler != "sum" {
			return nil, invalid("Handler must be echo, uppercase or sum; arbitrary code is not executed")
		}
		return createResource(st, service, "fn-", p, Params{"Handler": handler, "Invocations": 0, "State": "Active"})
	case "lambda/Invoke":
		fn, err := getResource(st, service, text(p, "Id"))
		if err != nil {
			return nil, err
		}
		result, err := builtin(text(Params(fn), "Handler"), p["Payload"])
		if err != nil {
			return nil, err
		}
		fn["Invocations"] = number(Params(fn), "Invocations", 0) + 1
		record(st, service, action, map[string]any{"Function": p["Id"], "Result": result})
		return map[string]any{"StatusCode": 200, "Result": result}, nil
	case "iam/CreatePolicy":
		statements, ok := p["Statements"].([]any)
		if !ok || len(statements) == 0 {
			return nil, invalid("Statements must be a non-empty array of {Effect, Action, Resource}")
		}
		for _, raw := range statements {
			statement, ok := raw.(map[string]any)
			if !ok || (statement["Effect"] != "Allow" && statement["Effect"] != "Deny") ||
				text(Params(statement), "Action") == "" || text(Params(statement), "Resource") == "" {
				return nil, invalid("Each statement requires Effect Allow/Deny and string Action/Resource values")
			}
		}
		return createResource(st, service, "policy-", p, Params{"Statements": statements})
	case "iam/Simulate":
		policy, err := getResource(st, service, text(p, "Id"))
		if err != nil {
			return nil, err
		}
		if text(p, "Action") == "" || text(p, "Resource") == "" {
			return nil, invalid("Action and Resource are required")
		}
		decision := "implicitDeny"
		for _, raw := range policy["Statements"].([]any) {
			statement := Params(raw.(map[string]any))
			if wildcard(text(statement, "Action"), text(p, "Action")) && wildcard(text(statement, "Resource"), text(p, "Resource")) {
				if statement["Effect"] == "Deny" {
					decision = "explicitDeny"
					break
				}
				decision = "allowed"
			}
		}
		return map[string]any{"Decision": decision, "Enforced": false, "Note": "Educational evaluation; does not protect endpoints. No Conditions, roles, SCPs or resource policies."}, nil
	case "eventbridge/PutRule":
		source, detailType := text(p, "Source"), text(p, "DetailType")
		if source == "" && detailType == "" {
			return nil, invalid("Source or DetailType is required")
		}
		targetService, target := text(p, "TargetService"), text(p, "Target")
		if err := targetExists(st, targetService, target); err != nil {
			return nil, err
		}
		return createResource(st, service, "rule-", p, Params{
			"Source": source, "DetailType": detailType, "TargetService": targetService, "Target": target, "State": "ENABLED",
		})
	case "eventbridge/PutEvent":
		if text(p, "Source") == "" || text(p, "DetailType") == "" || obj(p, "Detail") == nil {
			return nil, invalid("Source, DetailType and Detail (JSON object) are required")
		}
		delivered := []string{}
		for ruleID, rule := range resources(st, service) {
			if rule["State"] != "ENABLED" ||
				(text(Params(rule), "Source") != "" && rule["Source"] != p["Source"]) ||
				(text(Params(rule), "DetailType") != "" && rule["DetailType"] != p["DetailType"]) {
				continue
			}
			targetService, target := text(Params(rule), "TargetService"), text(Params(rule), "Target")
			if err := targetExists(st, targetService, target); err != nil {
				return nil, err
			}
			eventJSON, _ := json.Marshal(map[string]any{"source": p["Source"], "detail-type": p["DetailType"], "detail": p["Detail"]})
			switch targetService {
			case "sqs":
				enqueue(st.Queues[target], string(eventJSON), 0)
			case "sns":
				if _, err := snsAction(st, "Publish", Params{"TopicArn": target, "Message": string(eventJSON)}); err != nil {
					return nil, err
				}
			case "lambda":
				if _, err := learningAction(st, "lambda", "Invoke", Params{"Id": target, "Payload": p["Detail"]}); err != nil {
					return nil, err
				}
			}
			delivered = append(delivered, ruleID)
		}
		record(st, service, action, p)
		return map[string]any{"EventId": id("evt-"), "MatchedRules": delivered}, nil
	}
	return nil, unsupported(service + "/" + action)
}

func wildcard(pattern, value string) bool {
	// path.Match treats slash specially; IAM's '*' must cross ARN path segments.
	pattern = strings.ReplaceAll(pattern, "/", "\x01")
	value = strings.ReplaceAll(value, "/", "\x01")
	ok, err := path.Match(pattern, value)
	return err == nil && ok
}

func targetExists(st *State, service, target string) error {
	switch service {
	case "sqs":
		if _, ok := st.Queues[target]; !ok {
			return missing("Queue", target)
		}
	case "sns":
		if _, ok := st.Topics[target]; !ok {
			return missing("Topic", target)
		}
	case "lambda":
		if _, err := getResource(st, service, target); err != nil {
			return err
		}
	default:
		return invalid("TargetService must be sqs, sns or lambda")
	}
	return nil
}

func createResource(st *State, service, prefix string, p, fields Params) (any, error) {
	name := text(p, "Name")
	if name == "" || len(name) > 100 {
		return nil, invalid("Name must contain 1-100 characters")
	}
	resourceID := id(prefix)
	fields["Id"], fields["Name"] = resourceID, name
	resources(st, service)[resourceID] = map[string]any(fields)
	record(st, service, "Create", fmt.Sprintf("%s (%s)", name, resourceID))
	return fields, nil
}
