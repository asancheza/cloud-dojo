package lab

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"time"
)

type CloudState struct {
	Storage       map[string]map[string]Object
	Queues        map[string]*Queue
	Topics        map[string]bool
	Subscriptions map[string]*CloudSubscription
	Collections   map[string]map[string]map[string]any
	Networks      map[string]*CloudNetwork
	VMs           map[string]*CloudVM
	Functions     map[string]*CloudFunction
	Roles         map[string]*CloudRole
}

type CloudSubscription struct {
	Name, Topic string
	Queue       *Queue
}
type CloudNetwork struct {
	ID, Name, CIDR string
	Subnets        map[string]*CloudSubnet
}
type CloudSubnet struct{ ID, Name, CIDR string }
type CloudVM struct{ ID, Name, NetworkID, SubnetID, Size, State string }
type CloudFunction struct {
	ID, Name, Handler string
	Invocations       int
}
type PolicyRule struct{ Effect, Action, Resource string }
type CloudRole struct {
	ID, Name   string
	Statements []PolicyRule
}

func cloudState(st *State, provider string) *CloudState {
	if st.Clouds == nil {
		st.Clouds = map[string]*CloudState{}
	}
	if st.Clouds[provider] == nil {
		st.Clouds[provider] = &CloudState{
			Storage: map[string]map[string]Object{}, Queues: map[string]*Queue{}, Topics: map[string]bool{},
			Subscriptions: map[string]*CloudSubscription{}, Collections: map[string]map[string]map[string]any{},
			Networks: map[string]*CloudNetwork{}, VMs: map[string]*CloudVM{}, Functions: map[string]*CloudFunction{},
			Roles: map[string]*CloudRole{},
		}
	}
	return st.Clouds[provider]
}

func policyDecision(rules []PolicyRule, action, resource string) string {
	decision := "implicitDeny"
	for _, rule := range rules {
		if wildcard(rule.Action, action) && wildcard(rule.Resource, resource) {
			if rule.Effect == "Deny" {
				return "explicitDeny"
			}
			decision = "allowed"
		}
	}
	return decision
}

func builtin(handler string, payload any) (any, error) {
	switch handler {
	case "echo":
		return payload, nil
	case "uppercase":
		s, ok := payload.(string)
		if !ok {
			return nil, invalid("uppercase requires a string Payload")
		}
		return strings.ToUpper(s), nil
	case "sum":
		values, ok := payload.([]any)
		if !ok {
			return nil, invalid("sum requires Payload to be a numeric array")
		}
		total := 0.0
		for _, raw := range values {
			n, ok := raw.(float64)
			if !ok {
				return nil, invalid("sum only accepts numbers")
			}
			total += n
		}
		// JSON encoding rejects overflow rather than persisting a non-finite result.
		if _, err := json.Marshal(total); err != nil {
			return nil, invalid("Numeric result out of range")
		}
		return total, nil
	}
	return nil, invalid("Handler must be echo, uppercase or sum")
}

func decodeParams(p Params, out any) error {
	b, err := json.Marshal(p)
	if err != nil {
		return invalid(err.Error())
	}
	if err := json.Unmarshal(b, out); err != nil {
		return invalid("Invalid parameters: " + err.Error())
	}
	return nil
}

func cloudAction(st *State, provider, category, action string, p Params) (any, error) {
	categories := map[string]string{
		"storage": "storage", "network": "network", "compute": "compute", "functions": "functions",
	}
	if provider == "azure" {
		categories["servicebus"], categories["cosmos"], categories["identity"] = "messages", "documents", "identity"
		categories["monitor"] = "monitor"
	} else {
		categories["pubsub"], categories["firestore"], categories["iam"] = "messages", "documents", "identity"
		categories["logging"] = "monitor"
	}
	kind, ok := categories[category]
	if !ok {
		return nil, unsupported(provider + "." + category)
	}
	c := cloudState(st, provider)
	var out any
	var err error
	switch kind {
	case "monitor":
		if err = only(p); err != nil {
			break
		}
		switch action {
		case "Logs":
			events := []map[string]any{}
			for _, event := range st.Events {
				if strings.HasPrefix(fmt.Sprint(event["service"]), provider+".") {
					events = append(events, event)
				}
			}
			out = map[string]any{"Events": events, "Simulated": true}
		case "Metrics":
			clusters := 0
			for _, cluster := range st.Clusters {
				if cluster.Provider == provider {
					clusters++
				}
			}
			out = map[string]any{"Storage": len(c.Storage), "Collections": len(c.Collections), "VMs": len(c.VMs), "Functions": len(c.Functions), "Clusters": clusters, "Topics": len(c.Topics), "Subscriptions": len(c.Subscriptions), "Simulated": true}
		default:
			err = unsupported(action)
		}
	case "storage":
		// The API is deliberately educational; these names are not Azure/GCP wire protocols.
		names := map[string]string{"CreateBucket": "CreateBucket", "ListBuckets": "ListBuckets", "PutObject": "PutObject", "GetObject": "GetObject", "ListObjects": "ListObjectsV2", "DeleteObject": "DeleteObject"}
		if provider == "azure" {
			names = map[string]string{"CreateContainer": "CreateBucket", "ListContainers": "ListBuckets", "PutBlob": "PutObject", "GetBlob": "GetObject", "ListBlobs": "ListObjectsV2", "DeleteBlob": "DeleteObject"}
		}
		canonical, exists := names[action]
		if !exists {
			return nil, unsupported(provider + ".storage/" + action)
		}
		allowed := map[string][]string{
			"CreateBucket": {"Bucket"}, "ListBuckets": {}, "PutObject": {"Bucket", "Key", "Body", "ContentType"},
			"GetObject": {"Bucket", "Key"}, "ListObjectsV2": {"Bucket", "Prefix"}, "DeleteObject": {"Bucket", "Key"},
		}
		keys := allowed[canonical]
		if provider == "azure" {
			for i, key := range keys {
				if key == "Bucket" {
					keys[i] = "Container"
				}
			}
		}
		if err = only(p, keys...); err != nil {
			return nil, err
		}
		params := Params{}
		for key, value := range p {
			if key == "Container" {
				key = "Bucket"
			}
			params[key] = value
		}
		shadow := State{Buckets: c.Storage, Events: []map[string]any{}}
		out, err = s3Action(&shadow, canonical, params)
		if o, ok := out.(Object); ok {
			out = map[string]any{"Body": string(o.Data), "ETag": o.ETag, "ContentType": o.ContentType}
		}
		if provider == "azure" && err == nil {
			if m, ok := out.(map[string]any); ok && canonical == "ListBuckets" {
				out = map[string]any{"Containers": m["Buckets"]}
			}
		}
	case "documents":
		out, err = cloudDocuments(c, action, p)
	case "messages":
		out, err = cloudMessages(c, provider, action, p)
	case "network":
		out, err = cloudNetwork(c, action, p)
	case "compute":
		out, err = cloudCompute(c, provider, action, p)
	case "functions":
		out, err = cloudFunctions(c, action, p)
	case "identity":
		switch action {
		case "CreateRole":
			if err = only(p, "Name", "Statements"); err != nil {
				break
			}
			var input struct {
				Name       string
				Statements []PolicyRule
			}
			if err = decodeParams(p, &input); err != nil {
				break
			}
			if !resourceName.MatchString(input.Name) || len(input.Statements) == 0 {
				err = invalid("Name and Statements are required")
				break
			}
			for _, rule := range input.Statements {
				if (rule.Effect != "Allow" && rule.Effect != "Deny") || rule.Action == "" || rule.Resource == "" {
					err = invalid("Statements requires Effect Allow/Deny and string Action/Resource values")
				}
			}
			if err != nil {
				break
			}
			role := &CloudRole{ID: id("role-"), Name: input.Name, Statements: input.Statements}
			c.Roles[role.ID] = role
			out = role
		case "List":
			err = only(p)
			out = c.Roles
		case "Simulate":
			if err = only(p, "Id", "Action", "Resource"); err != nil {
				break
			}
			role := c.Roles[text(p, "Id")]
			if role == nil {
				err = missing("Rol", text(p, "Id"))
			} else if text(p, "Action") == "" || text(p, "Resource") == "" {
				err = invalid("Action and Resource are required")
			} else {
				out = map[string]any{"Decision": policyDecision(role.Statements, text(p, "Action"), text(p, "Resource")), "Enforced": false, "Note": "Only WorkloadRequest enforces this local role; this is not real Azure RBAC or Google IAM"}
			}
		default:
			err = unsupported(action)
		}
	}
	if err != nil {
		return nil, err
	}
	if action != "List" && !strings.HasPrefix(action, "Get") && !strings.HasPrefix(action, "List") && action != "Simulate" && action != "Logs" && action != "Metrics" {
		record(st, provider+"."+category, action, text(p, "Name"))
	}
	return out, nil
}

func cloudDocuments(c *CloudState, action string, p Params) (any, error) {
	fields := map[string][]string{
		"CreateCollection": {"Collection"}, "ListCollections": {}, "PutDocument": {"Collection", "Id", "Document"},
		"GetDocument": {"Collection", "Id"}, "DeleteDocument": {"Collection", "Id"}, "ListDocuments": {"Collection"},
	}
	keys, ok := fields[action]
	if !ok {
		return nil, unsupported(action)
	}
	if err := only(p, keys...); err != nil {
		return nil, err
	}
	name, docID := text(p, "Collection"), text(p, "Id")
	if action == "ListCollections" {
		names := make([]string, 0, len(c.Collections))
		for n := range c.Collections {
			names = append(names, n)
		}
		sort.Strings(names)
		return map[string]any{"Collections": names}, nil
	}
	if action == "CreateCollection" {
		if !resourceName.MatchString(name) {
			return nil, invalid("Invalid Collection")
		}
		if c.Collections[name] == nil {
			c.Collections[name] = map[string]map[string]any{}
		}
		return map[string]any{"Collection": name}, nil
	}
	collection, ok := c.Collections[name]
	if !ok {
		return nil, missing("Collection", name)
	}
	if action == "ListDocuments" {
		return map[string]any{"Documents": collection, "Count": len(collection)}, nil
	}
	if !resourceName.MatchString(docID) {
		return nil, invalid("Invalid document Id")
	}
	switch action {
	case "PutDocument":
		doc := obj(p, "Document")
		if doc == nil {
			return nil, invalid("Document must be a JSON object")
		}
		collection[docID] = map[string]any(doc)
		return map[string]any{"Id": docID, "Document": doc}, nil
	case "GetDocument":
		doc, exists := collection[docID]
		return map[string]any{"Exists": exists, "Document": doc}, nil
	case "DeleteDocument":
		delete(collection, docID)
		return map[string]any{}, nil
	}
	return nil, unsupported(action)
}

func cloudMessages(c *CloudState, provider, action string, p Params) (any, error) {
	fields := map[string][]string{
		"CreateTopic": {"Name"}, "CreateSubscription": {"Name", "Topic"},
		"Publish": {"Topic", "Body"}, "List": {},
	}
	if provider == "azure" {
		fields["CreateQueue"], fields["SendMessage"] = []string{"Name"}, []string{"Queue", "Body"}
		fields["ReceiveMessage"], fields["CompleteMessage"] = []string{"Queue", "Subscription"}, []string{"Queue", "Subscription", "LockToken"}
	} else {
		fields["Pull"], fields["Acknowledge"] = []string{"Subscription"}, []string{"Subscription", "AckId"}
	}
	keys, ok := fields[action]
	if !ok {
		return nil, unsupported(action)
	}
	if err := only(p, keys...); err != nil {
		return nil, err
	}
	name := text(p, "Name")
	switch action {
	case "List":
		return map[string]any{"Queues": c.Queues, "Topics": c.Topics, "Subscriptions": c.Subscriptions}, nil
	case "CreateQueue", "CreateTopic", "CreateSubscription":
		if !resourceName.MatchString(name) {
			return nil, invalid("Invalid Name")
		}
		switch action {
		case "CreateQueue":
			if c.Queues[name] == nil {
				c.Queues[name] = &Queue{Name: name, Visibility: 30, Messages: []*Message{}}
			}
		case "CreateTopic":
			c.Topics[name] = true
		case "CreateSubscription":
			topic := text(p, "Topic")
			if !c.Topics[topic] {
				return nil, missing("Topic", topic)
			}
			if existing := c.Subscriptions[name]; existing != nil {
				if existing.Topic != topic {
					return nil, invalid("The subscription already points to another topic")
				}
			} else {
				c.Subscriptions[name] = &CloudSubscription{Name: name, Topic: topic, Queue: &Queue{Name: name, Visibility: 30, Messages: []*Message{}}}
			}
		}
		return map[string]any{"Name": name}, nil
	case "Publish", "SendMessage":
		body := text(p, "Body")
		if body == "" || len(body) > 262144 {
			return nil, invalid("Body must contain 1-262144 bytes")
		}
		if action == "SendMessage" {
			q := c.Queues[text(p, "Queue")]
			if q == nil {
				return nil, missing("Queue", text(p, "Queue"))
			}
			return map[string]any{"MessageId": enqueue(q, body, 0)}, nil
		}
		topic := text(p, "Topic")
		if !c.Topics[topic] {
			return nil, missing("Topic", topic)
		}
		messageID := id("message-")
		delivered := 0
		for _, sub := range c.Subscriptions {
			if sub.Topic == topic {
				enqueue(sub.Queue, body, 0)
				sub.Queue.Messages[len(sub.Queue.Messages)-1].ID = messageID
				delivered++
			}
		}
		return map[string]any{"MessageId": messageID, "DeliveredSubscriptions": delivered}, nil
	}
	var q *Queue
	if sub := text(p, "Subscription"); sub != "" {
		subscription := c.Subscriptions[sub]
		if subscription == nil {
			return nil, missing("Subscription", sub)
		}
		q = subscription.Queue
		if text(p, "Queue") != "" {
			return nil, invalid("Use Queue or Subscription, not both")
		}
	} else if provider == "azure" {
		q = c.Queues[text(p, "Queue")]
	}
	if q == nil {
		return nil, missing("Queue or subscription", "")
	}
	now := time.Now().UnixMilli()
	if action == "ReceiveMessage" || action == "Pull" {
		messages := []map[string]any{}
		for _, message := range q.Messages {
			if message.VisibleAt > now {
				continue
			}
			message.Receipt = id("ack-")
			message.Received++
			message.VisibleAt = now + 30000
			receiptKey := "AckId"
			if provider == "azure" {
				receiptKey = "LockToken"
			}
			messages = append(messages, map[string]any{"MessageId": message.ID, "Body": message.Body, receiptKey: message.Receipt, "DeliveryCount": message.Received})
			break
		}
		return map[string]any{"Messages": messages, "LockSeconds": 30}, nil
	}
	receipt := text(p, "AckId")
	if provider == "azure" {
		receipt = text(p, "LockToken")
	}
	for i, message := range q.Messages {
		if receipt != "" && message.Receipt == receipt && message.VisibleAt > now {
			q.Messages = append(q.Messages[:i], q.Messages[i+1:]...)
			return map[string]any{"Acknowledged": true}, nil
		}
	}
	return nil, invalid("Receipt not found, replaced or expired")
}

func cloudNetwork(c *CloudState, action string, p Params) (any, error) {
	fields := map[string][]string{"CreateNetwork": {"Name", "CIDR"}, "CreateSubnet": {"Name", "NetworkId", "CIDR"}, "List": {}}
	keys, ok := fields[action]
	if !ok {
		return nil, unsupported(action)
	}
	if err := only(p, keys...); err != nil {
		return nil, err
	}
	if action == "List" {
		return c.Networks, nil
	}
	if !resourceName.MatchString(text(p, "Name")) {
		return nil, invalid("Invalid Name")
	}
	cidr, err := netip.ParsePrefix(text(p, "CIDR"))
	if err != nil || !cidr.Addr().Is4() || cidr.Bits() < 16 || cidr.Bits() > 28 {
		return nil, invalid("An IPv4 CIDR between /16 and /28 is required")
	}
	cidr = cidr.Masked()
	if action == "CreateNetwork" {
		n := &CloudNetwork{ID: id("net-"), Name: text(p, "Name"), CIDR: cidr.String(), Subnets: map[string]*CloudSubnet{}}
		c.Networks[n.ID] = n
		return n, nil
	}
	n := c.Networks[text(p, "NetworkId")]
	if n == nil {
		return nil, missing("Network", text(p, "NetworkId"))
	}
	parent, _ := netip.ParsePrefix(n.CIDR)
	if cidr.Bits() < parent.Bits() || !parent.Contains(cidr.Addr()) {
		return nil, invalid("Subnet is outside the network")
	}
	for _, sub := range n.Subnets {
		existing, _ := netip.ParsePrefix(sub.CIDR)
		if existing.Overlaps(cidr) {
			return nil, invalid("Overlapping subnet")
		}
	}
	sub := &CloudSubnet{ID: id("subnet-"), Name: text(p, "Name"), CIDR: cidr.String()}
	n.Subnets[sub.ID] = sub
	return sub, nil
}

func cloudCompute(c *CloudState, provider, action string, p Params) (any, error) {
	fields := map[string][]string{"CreateVM": {"Name", "NetworkId", "SubnetId", "Size"}, "StartVM": {"Id"}, "StopVM": {"Id"}, "List": {}}
	keys, ok := fields[action]
	if !ok {
		return nil, unsupported(action)
	}
	if err := only(p, keys...); err != nil {
		return nil, err
	}
	if action == "List" {
		return c.VMs, nil
	}
	if action == "CreateVM" {
		n := c.Networks[text(p, "NetworkId")]
		if n == nil || n.Subnets[text(p, "SubnetId")] == nil {
			return nil, invalid("NetworkId/SubnetId do not belong to the same network")
		}
		size := text(p, "Size")
		if (provider == "azure" && size != "Standard_B1s" && size != "Standard_B2s") || (provider == "gcp" && size != "e2-micro" && size != "e2-small") {
			return nil, invalid("Size is not supported by this provider")
		}
		if !resourceName.MatchString(text(p, "Name")) {
			return nil, invalid("Invalid Name")
		}
		vm := &CloudVM{ID: id("vm-"), Name: text(p, "Name"), NetworkID: n.ID, SubnetID: text(p, "SubnetId"), Size: size, State: "running"}
		c.VMs[vm.ID] = vm
		return vm, nil
	}
	vm := c.VMs[text(p, "Id")]
	if vm == nil {
		return nil, missing("VM", text(p, "Id"))
	}
	vm.State = map[string]string{"StartVM": "running", "StopVM": "stopped"}[action]
	return vm, nil
}

func cloudFunctions(c *CloudState, action string, p Params) (any, error) {
	fields := map[string][]string{"CreateFunction": {"Name", "Handler"}, "Invoke": {"Id", "Payload"}, "List": {}}
	keys, ok := fields[action]
	if !ok {
		return nil, unsupported(action)
	}
	if err := only(p, keys...); err != nil {
		return nil, err
	}
	switch action {
	case "List":
		return c.Functions, nil
	case "CreateFunction":
		name, handler := text(p, "Name"), text(p, "Handler")
		if !resourceName.MatchString(name) || (handler != "echo" && handler != "sum" && handler != "uppercase") {
			return nil, invalid("Name and Handler echo/sum/uppercase are required")
		}
		fn := &CloudFunction{ID: id("fn-"), Name: name, Handler: handler}
		c.Functions[fn.ID] = fn
		return fn, nil
	case "Invoke":
		fn := c.Functions[text(p, "Id")]
		if fn == nil {
			return nil, missing("Function", text(p, "Id"))
		}
		result, err := builtin(fn.Handler, p["Payload"])
		if err != nil {
			return nil, err
		}
		fn.Invocations++
		return map[string]any{"Result": result, "Invocations": fn.Invocations}, nil
	}
	return nil, fmt.Errorf("unhandled internal operation: %s", action)
}
