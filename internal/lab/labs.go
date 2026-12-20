package lab

import (
	"encoding/json"
	"fmt"
)

type Lab struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Level    string   `json:"level"`
	Summary  string   `json:"summary"`
	Flow     []string `json:"flow"`
	Learn    []string `json:"learn"`
	Reality  string   `json:"reality"`
	Template string   `json:"template"`
	Provider string   `json:"provider,omitempty"`
	Track    string   `json:"track,omitempty"`
}

var baseLabs = []Lab{
	{
		ID: "network", Title: "Web application and private database", Level: "01 / Infrastructure",
		Summary: "Build a /16 VPC, two /24 subnets, a web instance and a database in the private subnet.",
		Flow:    []string{"VPC 10.42.0.0/16", "Public subnet / EC2", "Private subnet / RDS"},
		Learn: []string{
			"A VPC is a logical network; subnets divide its address space.",
			"Subnet CIDRs must not overlap and must belong to the VPC.",
			"Separating the web and data tiers helps reduce the exposed attack surface.",
			"Experiment: stop EC2, check connectivity and start it again.",
		},
		Reality:  "In AWS, a subnet is public because of its route to an Internet Gateway, not a label. Here, public/private is a classification. There are no operating systems, sockets, SQL, SGs, NACLs, NAT, routes, Availability Zones or Multi-AZ. CheckConnection only checks the VPC and a running instance.",
		Template: "# Educational blueprint: NOT executable CloudFormation\nVPC:\n  CIDR: 10.42.0.0/16\n  Subnets:\n    Web: { CIDR: 10.42.1.0/24, Access: public }\n    Data: { CIDR: 10.42.2.0/24, Access: private }\nEC2:\n  InstanceType: t3.micro\n  Subnet: Web\nRDS:\n  Engine: postgres\n  Subnet: Data",
	},
	{
		ID: "orders", Title: "Decoupled orders with events", Level: "02 / Serverless",
		Summary: "EventBridge filters orders and delivers them to SQS. Manually follow the consumer workflow with Lambda, DynamoDB and S3.",
		Flow:    []string{"Order / EventBridge", "SQS / buffer", "Lambda / manual consumer", "DynamoDB + S3"},
		Learn: []string{
			"EventBridge routes events by source and detail-type; SQS retains them until consumed.",
			"Receiving does not delete: use the receipt handle to acknowledge with DeleteMessage.",
			"Consumers should normally be idempotent: standard SQS provides at-least-once delivery.",
			"Run each step and inspect the data and logs; there is no automatic event-source mapping.",
		},
		Reality:  "EventBridge -> SQS delivery is automatic and synchronous. Lambda, DynamoDB writes and S3 archival are independent manual steps, not a real transaction or automatic pipeline. Retries, DLQs and random duplicate deliveries are not simulated.",
		Template: "# Educational blueprint: NOT executable CloudFormation\nEventBridgeRule:\n  Source: shop.orders\n  DetailType: OrderCreated\n  Target: SQS lab-orders\nConsumer:\n  Function: Lambda echo\n  Trigger: manual (no event-source mapping)\nStorage:\n  Table: lab-orders (HASH: orderId)\n  Bucket: lab-orders-archive",
	},
	{
		ID: "fanout", Title: "Notification fan-out and permissions", Level: "03 / Integrations",
		Summary: "Publish once to SNS and observe the same message in two independent queues. Evaluate allow and deny permissions.",
		Flow:    []string{"Publisher", "SNS / topic", "SQS billing + SQS shipping", "IAM / separate evaluator"},
		Learn: []string{
			"SNS distributes messages; each SQS subscriber maintains its own backlog.",
			"Consuming one queue does not delete messages from the other.",
			"IAM starts with implicitDeny; Allow grants access and explicit Deny takes precedence.",
			"Try another ARN when simulating permissions and compare the results.",
		},
		Reality:  "Only SQS subscriptions with a JSON envelope are supported; no email, SMS, HTTP or SNS signatures. IAM is a separate evaluator and does not enforce API permissions. AWS requires queue policies allowing sns:SendMessage and appropriate roles.",
		Template: "# Educational blueprint: NOT executable CloudFormation\nTopic: lab-notifications\nSubscriptions:\n  - { Protocol: sqs, Queue: lab-billing }\n  - { Protocol: sqs, Queue: lab-shipping }\nPolicy:\n  Allow: sns:Publish -> arn:aws:sns:us-east-1:000000000000:lab-*\n  Deny: sns:Publish -> arn:aws:sns:us-east-1:000000000000:lab-blocked",
	},
	{
		ID: "storage", Title: "Files, prefixes and copies in S3", Level: "04 / Storage",
		Summary: "Organize objects by prefix, save a manual copy and observe that overwriting a key does not retain its previous version.",
		Flow:    []string{"JSON file", "S3 / incoming/", "Manual copy / backup/", "Overwrite and cleanup"},
		Learn: []string{
			"A prefix organizes keys; it does not create real directories.",
			"PutObject on the same key replaces its content and may change its ETag.",
			"A copy in another bucket is not versioning, replication or automatic backup.",
			"Compare the updated original with the copy and delete only a temporary object.",
		},
		Reality:  "Both files are written manually. There is no CopyObject, versioning, lifecycle, Object Lock or replication. An AWS backup strategy needs retention policies and verified restores; this exercise only practices an independent copy.",
		Template: "# Educational blueprint: NOT executable CloudFormation\nBuckets:\n  lab-storage-assets:\n    incoming/orders.json: current content\n    tmp/scratch.txt: temporary object\n  lab-storage-backup:\n    snapshots/orders.json: initial manual copy\nWorkflow: write -> copy manually -> overwrite -> compare",
	},
	{
		ID: "catalog", Title: "Multitenant catalog with DynamoDB", Level: "05 / Data modeling",
		Summary: "Use tenant as the partition key and sku as the sort key. Distinguish replacing an item from creating another.",
		Flow:    []string{"Tenant + product", "HASH tenant / RANGE sku", "PutItem and GetItem", "Replace and delete"},
		Learn: []string{
			"An item is identified by the complete HASH and RANGE combination.",
			"Two tenants can store the same sku under different keys.",
			"PutItem replaces the entire existing item: it does not increment stock or merge fields.",
			"GetItem for a missing key returns a response without Item; Scan reads the entire table.",
		},
		Reality:  "tenant is part of the key, not a security boundary between tenants. There is no enforced IAM, Query, indexes, conditions or transactions. Repeating an identical PutItem preserves the same state but does not provide concurrency control or exactly-once execution.",
		Template: "# Educational blueprint: NOT executable CloudFormation\nTable: lab-catalog\nBillingMode: PAY_PER_REQUEST\nKeys:\n  HASH: tenant (S)\n  RANGE: sku (S)\nItems:\n  - { tenant: acme, sku: book, stock: 5 }\n  - { tenant: globex, sku: book, stock: 9 }",
	},
	{
		ID: "queues", Title: "Redelivery and visibility in SQS", Level: "06 / Messaging",
		Summary: "Simulate a consumer that does not acknowledge its work: receive the same message twice and observe receipt handle rotation.",
		Flow:    []string{"Producer", "SQS lab-queues", "Receive without acknowledging", "Redelivery / new receipt"},
		Learn: []string{
			"Receiving with VisibilityTimeout=0 allows immediate redelivery without waiting.",
			"MessageId stays the same and each receive generates a different ReceiptHandle.",
			"ApproximateReceiveCount increases; visibility does not mean the message was deleted.",
			"As an extension, copy the latest receipt into DeleteMessage to acknowledge the work.",
		},
		Reality:  "Redelivery is forced using zero visibility, not real failures or random duplicates. Steps leave messages unacknowledged for inspection. There is no DLQ, redrive, FIFO or long polling; acknowledging or purging messages changes backlog checks.",
		Template: "# Educational blueprint: NOT executable CloudFormation\nQueue: lab-queues\nVisibilityTimeout: 30\nMessages: [job-001, job-002]\nExperiment:\n  - receive job-001 with visibility 0\n  - receive it again and compare receipts\n  - receive up to two messages with visibility 60\n  - inspect visible and invisible messages\nExtension: acknowledge with DeleteMessage and the latest ReceiptHandle",
	},
	{
		ID: "routing", Title: "Selective event routing", Level: "07 / Event architecture",
		Summary: "Separate approved and cancelled payments into different queues while an audit function receives events from the correct source.",
		Flow:    []string{"source: lab.routing", "EventBridge / rules", "SQS approved or cancelled", "Lambda echo / audit"},
		Learn: []string{
			"Source and DetailType use exact matching; rule conditions are combined with AND.",
			"An event can match multiple rules and reach multiple targets.",
			"A different source does not match; an unknown type only reaches the general audit rule.",
			"Inspect MatchedRules and compare the bodies in both queues.",
		},
		Reality:  "Rules use exact equality, not the full AWS event pattern language. Auditing uses a built-in Lambda echo handler with locally logged results, not a durable audit store. Delivery is synchronous without retries.",
		Template: "# Educational blueprint: NOT executable CloudFormation\nSource: lab.routing\nRules:\n  Paid:\n    DetailType: PaymentApproved\n    Target: SQS lab-routing-paid\n  Cancelled:\n    DetailType: PaymentCancelled\n    Target: SQS lab-routing-cancelled\n  Audit:\n    DetailType: any\n    Target: Lambda echo",
	},
	{
		ID: "isolation", Title: "Two VPCs and logical isolation", Level: "08 / Networking",
		Summary: "Compare an application next to its database with one in a different VPC. Also experiment with a stopped instance.",
		Flow:    []string{"Data VPC / EC2 + RDS", "Logical check", "External VPC / EC2", "No inter-VPC connection"},
		Learn: []string{
			"Each instance and database belongs to its subnet's VPC.",
			"In this model, sharing a VPC and being running allows logical connectivity.",
			"An instance in another VPC cannot reach the data in this simulation.",
			"Stopping and recovering the instance distinguishes logical networking from availability.",
		},
		Reality:  "No packets are sent and routes, SGs, NACLs, peering, VPN and Transit Gateway are not modeled. In AWS, sharing a VPC does not guarantee connectivity, and different VPCs can connect with additional configuration. CheckConnection only checks a shared VPC and a running instance.",
		Template: "# Educational blueprint: NOT executable CloudFormation\nDataVPC:\n  CIDR: 10.80.0.0/16\n  PrivateSubnet: 10.80.1.0/24\n  Resources: [EC2 local-app, RDS postgres]\nOtherVPC:\n  CIDR: 10.90.0.0/16\n  PrivateSubnet: 10.90.1.0/24\n  Resources: [EC2 external-app]\nInterVPCConnectivity: not simulated",
	},
	{
		ID: "observability", Title: "Functions, logs and metrics", Level: "09 / Observability",
		Summary: "Invoke two built-in handlers, inspect their results and publish an educational orders-processed metric.",
		Flow:    []string{"Lambda sum + uppercase", "Invocation results", "CloudWatch / logs", "Manually published metric"},
		Learn: []string{
			"Each handler needs its own input type: sum takes numbers and uppercase takes a string.",
			"Logs let you inspect results; metrics represent aggregated values.",
			"PutMetric stores the supplied value; it does not increment it automatically.",
			"Publish 2 again and observe that it replaces the previous value instead of adding to it.",
		},
		Reality:  "Handlers are built-in functions, not AWS runtimes. The metric is published manually, not calculated from logs. Only its latest value and the latest 200 instrumented events are retained; there are no time series, alarms or remote dashboards.",
		Template: "# Educational blueprint: NOT executable CloudFormation\nFunctions:\n  total: { Handler: sum, Payload: [19, 23] }\n  normalize: { Handler: uppercase, Payload: order confirmed }\nMetric:\n  Name: Lab/Observability/OrdersProcessed\n  Value: 2\n  Unit: Count\n  Publishing: manual\nLogs: latest 200 local events",
	},
}

var labs = append(baseLabs, multiCloudLabCatalog()...)

type Step struct {
	Title    string        `json:"title"`
	Service  string        `json:"service"`
	Action   string        `json:"action"`
	Params   Params        `json:"params"`
	Expected Params        `json:"expected,omitempty"`
	Examples []CodeExample `json:"examples"`
}

func labDefinition(name string) *Lab {
	for i := range labs {
		if labs[i].ID == name {
			return &labs[i]
		}
	}
	return nil
}

func deployLab(st *State, name, base string) (any, error) {
	if labDefinition(name) == nil {
		return nil, missing("Lab", name)
	}
	if existing := resources(st, "labs")[name]; existing != nil {
		return labResult(name, existing, base)
	}
	refs := map[string]any{}
	call := func(service, action string, p Params, ref, field string) error {
		out, err := execute(st, service, action, p, base)
		if err != nil {
			return err
		}
		if ref != "" {
			b, err := json.Marshal(out)
			if err != nil {
				return err
			}
			var m map[string]any
			if err = json.Unmarshal(b, &m); err != nil {
				return err
			}
			refs[ref] = m[field]
		}
		return nil
	}
	// Refuse collisions rather than adopting or overwriting resources created by the learner.
	queueNames := map[string][]string{
		"orders": {"lab-orders"}, "fanout": {"lab-billing", "lab-shipping"},
		"queues": {"lab-queues"}, "routing": {"lab-routing-paid", "lab-routing-cancelled"},
	}
	for _, q := range queueNames[name] {
		if st.Queues[q] != nil {
			return nil, &APIError{"ResourceConflict", "The lab requires an unused name: " + q, 409}
		}
	}
	bucketNames := map[string][]string{
		"orders": {"lab-orders-archive"}, "storage": {"lab-storage-assets", "lab-storage-backup"},
	}
	for _, bucket := range bucketNames[name] {
		if _, exists := st.Buckets[bucket]; exists {
			return nil, &APIError{"ResourceConflict", "The lab requires an unused name: " + bucket, 409}
		}
	}
	tableNames := map[string]string{"orders": "lab-orders", "catalog": "lab-catalog"}
	if table := tableNames[name]; table != "" && st.Tables[table] != nil {
		return nil, &APIError{"ResourceConflict", "The lab requires an unused name: " + table, 409}
	}
	if name == "fanout" && st.Topics[arn("sns", "lab-notifications")] != nil {
		return nil, &APIError{"ResourceConflict", "Topic lab-notifications already exists", 409}
	}
	if name == "observability" && resources(st, "cloudwatch")["Lab/Observability/OrdersProcessed"] != nil {
		return nil, &APIError{"ResourceConflict", "Metric Lab/Observability/OrdersProcessed already exists", 409}
	}
	var err error
	switch name {
	case "network":
		err = call("vpc", "CreateVPC", Params{"Name": "lab-network", "CIDR": "10.42.0.0/16"}, "vpc", "Id")
		if err == nil {
			err = call("vpc", "CreateSubnet", Params{"Name": "web-public", "CIDR": "10.42.1.0/24", "VpcId": refs["vpc"], "Access": "public"}, "webSubnet", "Id")
		}
		if err == nil {
			err = call("vpc", "CreateSubnet", Params{"Name": "data-private", "CIDR": "10.42.2.0/24", "VpcId": refs["vpc"], "Access": "private"}, "dataSubnet", "Id")
		}
		if err == nil {
			err = call("ec2", "RunInstance", Params{"Name": "web", "SubnetId": refs["webSubnet"], "InstanceType": "t3.micro"}, "instance", "Id")
		}
		if err == nil {
			err = call("rds", "CreateDatabase", Params{"Name": "app-data", "SubnetId": refs["dataSubnet"], "Engine": "postgres"}, "database", "Id")
		}
	case "orders":
		err = call("sqs", "CreateQueue", Params{"QueueName": "lab-orders"}, "queue", "QueueUrl")
		if err == nil {
			err = call("s3", "CreateBucket", Params{"Bucket": "lab-orders-archive"}, "", "")
		}
		if err == nil {
			err = call("dynamodb", "CreateTable", Params{
				"TableName": "lab-orders", "BillingMode": "PAY_PER_REQUEST",
				"KeySchema":            []any{map[string]any{"AttributeName": "orderId", "KeyType": "HASH"}},
				"AttributeDefinitions": []any{map[string]any{"AttributeName": "orderId", "AttributeType": "S"}},
			}, "", "")
		}
		if err == nil {
			err = call("lambda", "CreateFunction", Params{"Name": "order-worker", "Handler": "echo"}, "function", "Id")
		}
		if err == nil {
			err = call("eventbridge", "PutRule", Params{
				"Name": "new-orders", "Source": "shop.orders", "DetailType": "OrderCreated",
				"TargetService": "sqs", "Target": "lab-orders",
			}, "rule", "Id")
		}
	case "fanout":
		err = call("sqs", "CreateQueue", Params{"QueueName": "lab-billing"}, "billing", "QueueUrl")
		if err == nil {
			err = call("sqs", "CreateQueue", Params{"QueueName": "lab-shipping"}, "shipping", "QueueUrl")
		}
		if err == nil {
			err = call("sns", "CreateTopic", Params{"Name": "lab-notifications"}, "topic", "TopicArn")
		}
		for _, q := range []string{"lab-billing", "lab-shipping"} {
			if err == nil {
				err = call("sns", "Subscribe", Params{"TopicArn": refs["topic"], "Protocol": "sqs", "Endpoint": arn("sqs", q)}, "", "")
			}
		}
		if err == nil {
			err = call("iam", "CreatePolicy", Params{"Name": "notification-publisher", "Statements": []any{
				map[string]any{"Effect": "Allow", "Action": "sns:Publish", "Resource": arn("sns", "lab-*")},
				map[string]any{"Effect": "Deny", "Action": "sns:Publish", "Resource": arn("sns", "lab-blocked")},
			}}, "policy", "Id")
		}
	case "storage":
		err = call("s3", "CreateBucket", Params{"Bucket": "lab-storage-assets"}, "assets", "Location")
		if err == nil {
			err = call("s3", "CreateBucket", Params{"Bucket": "lab-storage-backup"}, "backup", "Location")
		}
	case "catalog":
		err = call("dynamodb", "CreateTable", Params{
			"TableName": "lab-catalog", "BillingMode": "PAY_PER_REQUEST",
			"KeySchema": []any{
				map[string]any{"AttributeName": "tenant", "KeyType": "HASH"},
				map[string]any{"AttributeName": "sku", "KeyType": "RANGE"},
			},
			"AttributeDefinitions": []any{
				map[string]any{"AttributeName": "tenant", "AttributeType": "S"},
				map[string]any{"AttributeName": "sku", "AttributeType": "S"},
			},
		}, "", "")
		refs["table"] = "lab-catalog"
	case "queues":
		err = call("sqs", "CreateQueue", Params{"QueueName": "lab-queues"}, "queue", "QueueUrl")
	case "routing":
		err = call("sqs", "CreateQueue", Params{"QueueName": "lab-routing-paid"}, "paid", "QueueUrl")
		if err == nil {
			err = call("sqs", "CreateQueue", Params{"QueueName": "lab-routing-cancelled"}, "cancelled", "QueueUrl")
		}
		if err == nil {
			err = call("lambda", "CreateFunction", Params{"Name": "routing-audit", "Handler": "echo"}, "audit", "Id")
		}
		for _, route := range []struct{ kind, queue, ref string }{
			{"PaymentApproved", "lab-routing-paid", "paidRule"},
			{"PaymentCancelled", "lab-routing-cancelled", "cancelledRule"},
		} {
			if err == nil {
				err = call("eventbridge", "PutRule", Params{
					"Name": route.ref, "Source": "lab.routing", "DetailType": route.kind,
					"TargetService": "sqs", "Target": route.queue,
				}, route.ref, "Id")
			}
		}
		if err == nil {
			err = call("eventbridge", "PutRule", Params{
				"Name": "routing-audit", "Source": "lab.routing", "TargetService": "lambda", "Target": refs["audit"],
			}, "auditRule", "Id")
		}
	case "isolation":
		for _, network := range []struct{ ref, cidr, subnet string }{
			{"data", "10.80.0.0/16", "10.80.1.0/24"},
			{"other", "10.90.0.0/16", "10.90.1.0/24"},
		} {
			if err == nil {
				err = call("vpc", "CreateVPC", Params{"Name": "isolation-" + network.ref, "CIDR": network.cidr}, network.ref+"VPC", "Id")
			}
			if err == nil {
				err = call("vpc", "CreateSubnet", Params{
					"Name": "isolation-" + network.ref, "VpcId": refs[network.ref+"VPC"], "CIDR": network.subnet, "Access": "private",
				}, network.ref+"Subnet", "Id")
			}
			if err == nil {
				err = call("ec2", "RunInstance", Params{
					"Name": "isolation-" + network.ref, "SubnetId": refs[network.ref+"Subnet"], "InstanceType": "t3.micro",
				}, network.ref+"Instance", "Id")
			}
		}
		if err == nil {
			err = call("rds", "CreateDatabase", Params{"Name": "isolated-data", "SubnetId": refs["dataSubnet"], "Engine": "postgres"}, "database", "Id")
		}
	case "observability":
		err = call("lambda", "CreateFunction", Params{"Name": "observability-total", "Handler": "sum"}, "total", "Id")
		if err == nil {
			err = call("lambda", "CreateFunction", Params{"Name": "observability-normalize", "Handler": "uppercase"}, "normalize", "Id")
		}
		refs["metric"] = "Lab/Observability/OrdersProcessed"
	default:
		refs, err = deployMultiCloudLab(st, name, base)
	}
	if err != nil {
		return nil, err
	}
	resources(st, "labs")[name] = refs
	record(st, "labs", "Deploy", name)
	return labResult(name, refs, base)
}

func labResult(name string, refs map[string]any, base string) (any, error) {
	steps := []Step{}
	add := func(title, service, action string, p Params) {
		steps = append(steps, Step{Title: title, Service: service, Action: action, Params: p})
	}
	switch name {
	case "network":
		add("Check logical connectivity", "rds", "CheckConnection", Params{"DatabaseId": refs["database"], "InstanceId": refs["instance"]})
		add("Insert an educational record", "rds", "InsertRow", Params{"Id": refs["database"], "Row": map[string]any{"id": 1, "name": "Ada"}})
		add("Query records (not SQL)", "rds", "SelectRows", Params{"Id": refs["database"]})
		add("Failure: stop the web tier", "ec2", "StopInstance", Params{"Id": refs["instance"]})
		add("Observe unavailable connectivity", "rds", "CheckConnection", Params{"DatabaseId": refs["database"], "InstanceId": refs["instance"]})
		add("Recover the web tier", "ec2", "StartInstance", Params{"Id": refs["instance"]})
	case "orders":
		add("1. Emit an order: automatic delivery to SQS", "eventbridge", "PutEvent", Params{"Source": "shop.orders", "DetailType": "OrderCreated", "Detail": map[string]any{"orderId": "o-001", "total": 42}})
		add("2. Inspect the queue without hiding the message", "sqs", "ReceiveMessage", Params{"QueueUrl": queueURL(base, "lab-orders"), "VisibilityTimeout": 0})
		add("3. Invoke the consumer manually", "lambda", "Invoke", Params{"Id": refs["function"], "Payload": map[string]any{"orderId": "o-001", "total": 42}})
		add("4. Save the result manually", "dynamodb", "PutItem", Params{"TableName": "lab-orders", "Item": map[string]any{"orderId": map[string]any{"S": "o-001"}, "status": map[string]any{"S": "processed"}, "total": map[string]any{"N": "42"}}})
		add("5. Archive the receipt manually", "s3", "PutObject", Params{"Bucket": "lab-orders-archive", "Key": "receipts/o-001.json", "Body": `{"orderId":"o-001","total":42}`, "ContentType": "application/json"})
		add("6. Get the order by key", "dynamodb", "GetItem", Params{"TableName": "lab-orders", "Key": map[string]any{"orderId": map[string]any{"S": "o-001"}}})
	case "fanout":
		add("Publish a notification", "sns", "Publish", Params{"TopicArn": refs["topic"], "Message": "Order o-001 confirmed"})
		add("Read the billing queue", "sqs", "ReceiveMessage", Params{"QueueUrl": queueURL(base, "lab-billing"), "VisibilityTimeout": 0})
		add("Read the shipping queue", "sqs", "ReceiveMessage", Params{"QueueUrl": queueURL(base, "lab-shipping"), "VisibilityTimeout": 0})
		add("IAM: allow", "iam", "Simulate", Params{"Id": refs["policy"], "Action": "sns:Publish", "Resource": refs["topic"]})
		add("IAM: explicit deny wins", "iam", "Simulate", Params{"Id": refs["policy"], "Action": "sns:Publish", "Resource": arn("sns", "lab-blocked")})
		add("IAM: implicit deny", "iam", "Simulate", Params{"Id": refs["policy"], "Action": "s3:GetObject", "Resource": "arn:aws:s3:::example/key"})
	case "storage":
		add("1. Save a file under incoming/", "s3", "PutObject", Params{"Bucket": "lab-storage-assets", "Key": "incoming/orders.json", "Body": `{"orderId":"o-001","status":"new"}`, "ContentType": "application/json"})
		add("2. Write the initial manual copy", "s3", "PutObject", Params{"Bucket": "lab-storage-backup", "Key": "snapshots/orders.json", "Body": `{"orderId":"o-001","status":"new"}`, "ContentType": "application/json"})
		add("3. Replace the original: compare its ETag", "s3", "PutObject", Params{"Bucket": "lab-storage-assets", "Key": "incoming/orders.json", "Body": `{"orderId":"o-001","status":"processed"}`, "ContentType": "application/json"})
		add("4. Read the updated content", "s3", "GetObject", Params{"Bucket": "lab-storage-assets", "Key": "incoming/orders.json"})
		add("5. Compare with the unchanged copy", "s3", "GetObject", Params{"Bucket": "lab-storage-backup", "Key": "snapshots/orders.json"})
		add("6. Create a temporary object", "s3", "PutObject", Params{"Bucket": "lab-storage-assets", "Key": "tmp/scratch.txt", "Body": "temporary"})
		add("7. Delete only the temporary object", "s3", "DeleteObject", Params{"Bucket": "lab-storage-assets", "Key": "tmp/scratch.txt"})
		add("8. List the incoming/ prefix", "s3", "ListObjectsV2", Params{"Bucket": "lab-storage-assets", "Prefix": "incoming/"})
	case "catalog":
		for _, item := range []struct{ tenant, sku, stock string }{
			{"acme", "book", "3"}, {"acme", "pen", "8"}, {"globex", "book", "9"}, {"acme", "book", "5"},
		} {
			title := "Save " + item.tenant + " / " + item.sku + " with stock " + item.stock
			if item.tenant == "acme" && item.sku == "book" && item.stock == "5" {
				title = "Replace acme / book: stock 5, not an increment"
			}
			add(title, "dynamodb", "PutItem", Params{"TableName": "lab-catalog", "Item": map[string]any{
				"tenant": map[string]any{"S": item.tenant}, "sku": map[string]any{"S": item.sku}, "stock": map[string]any{"N": item.stock},
			}})
		}
		add("Get using the complete composite key", "dynamodb", "GetItem", Params{"TableName": "lab-catalog", "Key": map[string]any{"tenant": map[string]any{"S": "acme"}, "sku": map[string]any{"S": "book"}}})
		add("Delete the acme pen product", "dynamodb", "DeleteItem", Params{"TableName": "lab-catalog", "Key": map[string]any{"tenant": map[string]any{"S": "acme"}, "sku": map[string]any{"S": "pen"}}})
		add("Get the deleted key: response without Item", "dynamodb", "GetItem", Params{"TableName": "lab-catalog", "Key": map[string]any{"tenant": map[string]any{"S": "acme"}, "sku": map[string]any{"S": "pen"}}})
		add("Inspect the two final items", "dynamodb", "Scan", Params{"TableName": "lab-catalog"})
	case "queues":
		add("1. Publish job-001", "sqs", "SendMessage", Params{"QueueUrl": queueURL(base, "lab-queues"), "MessageBody": `{"jobId":"job-001"}`})
		add("2. Receive without acknowledging or hiding: save the receipt", "sqs", "ReceiveMessage", Params{"QueueUrl": queueURL(base, "lab-queues"), "VisibilityTimeout": 0})
		add("3. Redeliver: same MessageId, new ReceiptHandle", "sqs", "ReceiveMessage", Params{"QueueUrl": queueURL(base, "lab-queues"), "VisibilityTimeout": 0})
		add("4. Publish job-002", "sqs", "SendMessage", Params{"QueueUrl": queueURL(base, "lab-queues"), "MessageBody": `{"jobId":"job-002"}`})
		add("5. Receive up to two messages and hide them for 60 seconds", "sqs", "ReceiveMessage", Params{"QueueUrl": queueURL(base, "lab-queues"), "MaxNumberOfMessages": 2, "VisibilityTimeout": 60})
		add("6. Try receiving again: hidden messages yield an empty Messages list", "sqs", "ReceiveMessage", Params{"QueueUrl": queueURL(base, "lab-queues"), "MaxNumberOfMessages": 2, "VisibilityTimeout": 0})
		add("7. View counters without deleting messages", "sqs", "GetQueueAttributes", Params{"QueueUrl": queueURL(base, "lab-queues"), "AttributeNames": []any{"All"}})
	case "routing":
		for _, event := range []struct{ title, source, kind string }{
			{"1. Approved payment: paid queue and audit", "lab.routing", "PaymentApproved"},
			{"2. Cancelled payment: cancelled queue and audit", "lab.routing", "PaymentCancelled"},
			{"3. Another source: no rules match", "other.source", "PaymentApproved"},
			{"4. Another type: audit only", "lab.routing", "InventoryAdjusted"},
		} {
			add(event.title, "eventbridge", "PutEvent", Params{"Source": event.source, "DetailType": event.kind, "Detail": map[string]any{"orderId": "o-routing"}})
		}
		for _, queue := range []string{"lab-routing-paid", "lab-routing-cancelled"} {
			add("Inspect "+queue, "sqs", "ReceiveMessage", Params{"QueueUrl": queueURL(base, queue), "VisibilityTimeout": 0})
		}
		add("View audit invocations in Lambda state", "lambda", "List", Params{})
	case "isolation":
		add("1. EC2 and RDS in the same VPC: Reachable true", "rds", "CheckConnection", Params{"DatabaseId": refs["database"], "InstanceId": refs["dataInstance"]})
		add("2. EC2 in another VPC: Reachable false", "rds", "CheckConnection", Params{"DatabaseId": refs["database"], "InstanceId": refs["otherInstance"]})
		add("3. Stop the instance next to RDS", "ec2", "StopInstance", Params{"Id": refs["dataInstance"]})
		add("4. Same VPC but stopped: Reachable false", "rds", "CheckConnection", Params{"DatabaseId": refs["database"], "InstanceId": refs["dataInstance"]})
		add("5. Recover the instance", "ec2", "StartInstance", Params{"Id": refs["dataInstance"]})
		add("6. Verify recovery: Reachable true", "rds", "CheckConnection", Params{"DatabaseId": refs["database"], "InstanceId": refs["dataInstance"]})
		add("7. Write an educational record to RDS", "rds", "InsertRow", Params{"Id": refs["database"], "Row": map[string]any{"test": "isolation", "status": "verified"}})
	case "observability":
		add("1. Calculate the total: result 42", "lambda", "Invoke", Params{"Id": refs["total"], "Payload": []any{19, 23}})
		add("2. Normalize text: ORDER CONFIRMED", "lambda", "Invoke", Params{"Id": refs["normalize"], "Payload": "order confirmed"})
		add("3. Manually publish the value 2", "cloudwatch", "PutMetric", Params{"Name": refs["metric"], "Value": 2, "Unit": "Count"})
		add("4. Publish 2 again: replace, do not accumulate", "cloudwatch", "PutMetric", Params{"Name": refs["metric"], "Value": 2, "Unit": "Count"})
		add("5. Inspect metrics and resource counters", "cloudwatch", "Metrics", Params{})
	default:
		steps = multiCloudLabSteps(name, refs)
	}
	logService := "cloudwatch"
	if definition := labDefinition(name); definition != nil {
		if definition.Provider == "azure" {
			logService = "azure.monitor"
		}
		if definition.Provider == "gcp" {
			logService = "gcp.logging"
		}
	}
	add("Inspect logs", logService, "Logs", Params{})
	for i := range steps {
		var err error
		steps[i].Examples, err = stepExamples(steps[i], base)
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{"id": name, "resources": refs, "steps": steps}, nil
}

func checkLab(st *State, name string) (any, error) {
	refs, ok := resources(st, "labs")[name]
	if !ok {
		return nil, missing("Lab deployment", name)
	}
	checks := []map[string]any{}
	add := func(title string, passed bool) {
		checks = append(checks, map[string]any{"title": title, "passed": passed})
	}
	switch name {
	case "network":
		instance := resources(st, "ec2")[fmt.Sprint(refs["instance"])]
		db := resources(st, "rds")[fmt.Sprint(refs["database"])]
		subnet := resources(st, "vpc")[fmt.Sprint(refs["dataSubnet"])]
		add("Web tier running", instance != nil && instance["State"] == "running")
		add("Data in a subnet labeled private", subnet != nil && subnet["Access"] == "private")
		add("Record inserted into the database", db != nil && len(db["Rows"].([]any)) > 0)
	case "orders":
		q := st.Queues["lab-orders"]
		table := st.Tables["lab-orders"]
		fn := resources(st, "lambda")[fmt.Sprint(refs["function"])]
		add("Event delivered to the queue", q != nil && len(q.Messages) > 0)
		add("Consumer invoked", fn != nil && number(Params(fn), "Invocations", 0) > 0)
		add("Order persisted", table != nil && len(table.Items) > 0)
		_, receipt := st.Buckets["lab-orders-archive"]["receipts/o-001.json"]
		add("Receipt archived in S3", receipt)
	case "fanout":
		for _, q := range []string{"lab-billing", "lab-shipping"} {
			queue := st.Queues[q]
			add("Notification present in "+q, queue != nil && len(queue.Messages) > 0)
		}
		add("Educational policy created", resources(st, "iam")[fmt.Sprint(refs["policy"])] != nil)
	case "storage":
		current, currentExists := st.Buckets["lab-storage-assets"]["incoming/orders.json"]
		backup, backupExists := st.Buckets["lab-storage-backup"]["snapshots/orders.json"]
		_, temporary := st.Buckets["lab-storage-assets"]["tmp/scratch.txt"]
		add("Original updated to processed", currentExists && string(current.Data) == `{"orderId":"o-001","status":"processed"}`)
		add("Initial copy retained independently", backupExists && string(backup.Data) == `{"orderId":"o-001","status":"new"}`)
		add("Content and ETag differ after overwriting", currentExists && backupExists && current.ETag != backup.ETag)
		add("Temporary object absent", !temporary)
	case "catalog":
		table := st.Tables["lab-catalog"]
		hasItem := func(tenant, sku, stock string) bool {
			if table == nil {
				return false
			}
			for _, item := range table.Items {
				t, _ := scalar(item["tenant"], "S")
				s, _ := scalar(item["sku"], "S")
				n, _ := scalar(item["stock"], "N")
				if t == tenant && s == sku && n == stock {
					return true
				}
			}
			return false
		}
		add("Two final items: no duplicate from replacement", table != nil && len(table.Items) == 2)
		add("acme / book replaced with stock 5", hasItem("acme", "book", "5"))
		add("globex / book retains stock 9", hasItem("globex", "book", "9"))
	case "queues":
		queue := st.Queues["lab-queues"]
		redelivered, received := false, 0
		if queue != nil {
			for _, message := range queue.Messages {
				redelivered = redelivered || message.Received >= 2
				if message.Receipt != "" {
					received++
				}
			}
		}
		add("At least one message received multiple times", redelivered)
		add("Two messages received, still unacknowledged", received >= 2)
		add("Backlog retained until DeleteMessage", queue != nil && len(queue.Messages) >= 2)
	case "routing":
		for _, route := range []struct{ queue, kind string }{
			{"lab-routing-paid", "PaymentApproved"}, {"lab-routing-cancelled", "PaymentCancelled"},
		} {
			queue := st.Queues[route.queue]
			correct := queue != nil && len(queue.Messages) > 0
			if correct {
				for _, message := range queue.Messages {
					var event map[string]any
					if json.Unmarshal([]byte(message.Body), &event) != nil || event["source"] != "lab.routing" || event["detail-type"] != route.kind {
						correct = false
						break
					}
				}
			}
			add(route.queue+" contains only its type and source", correct)
		}
		audit := resources(st, "lambda")[fmt.Sprint(refs["audit"])]
		add("Audit invoked for all three lab.routing events", audit != nil && number(Params(audit), "Invocations", 0) >= 3)
	case "isolation":
		db := resources(st, "rds")[fmt.Sprint(refs["database"])]
		local := resources(st, "ec2")[fmt.Sprint(refs["dataInstance"])]
		other := resources(st, "ec2")[fmt.Sprint(refs["otherInstance"])]
		add("Local application recovered next to the data", db != nil && local != nil && local["State"] == "running" && local["VpcId"] == db["VpcId"])
		add("External application remains in a different VPC", db != nil && other != nil && other["State"] == "running" && other["VpcId"] != db["VpcId"])
		add("Exercise record saved", db != nil && len(db["Rows"].([]any)) > 0)
	case "observability":
		for _, ref := range []string{"total", "normalize"} {
			fn := resources(st, "lambda")[fmt.Sprint(refs[ref])]
			add("Function "+ref+" invoked", fn != nil && number(Params(fn), "Invocations", 0) > 0)
		}
		metric := resources(st, "cloudwatch")[fmt.Sprint(refs["metric"])]
		add("Latest metric value is 2 Count, not an accumulated sum", metric != nil && number(Params(metric), "Value", -1) == 2 && metric["Unit"] == "Count")
	default:
		return checkMultiCloudLab(st, name, refs)
	}
	return map[string]any{"id": name, "checks": checks, "note": "Current-state checks do not certify a production AWS architecture."}, nil
}
