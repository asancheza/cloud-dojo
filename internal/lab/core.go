package lab

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Params map[string]any

func text(p Params, key string) string { s, _ := p[key].(string); return s }
func obj(p Params, key string) Params {
	m, _ := p[key].(map[string]any)
	return Params(m)
}
func number(p Params, key string, fallback int) int {
	v, ok := p[key]
	if !ok {
		return fallback
	}
	switch v := v.(type) {
	case float64:
		if v == float64(int(v)) {
			return int(v)
		}
	case string:
		n, err := strconv.Atoi(v)
		if err == nil {
			return n
		}
	case int:
		return v
	}
	return -1
}

func id(prefix string) string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(b[:])
}
func arn(service, resource string) string {
	return "arn:aws:" + service + ":" + region + ":" + account + ":" + resource
}
func queueURL(base, name string) string { return base + "/" + account + "/" + name }
func queueName(p Params) string {
	u, err := url.Parse(text(p, "QueueUrl"))
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Path, "/"+account+"/")
}
func record(st *State, service, action string, detail any) {
	st.Events = append(st.Events, map[string]any{
		"time": time.Now().UTC().Format(time.RFC3339Nano), "service": service, "action": action, "detail": detail,
	})
	if len(st.Events) > 200 {
		st.Events = st.Events[len(st.Events)-200:]
	}
}

var resourceName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)
var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

func execute(st *State, service, action string, p Params, base string) (any, error) {
	if st.trace != nil {
		return traceOperation(st, service, action, p, base)
	}
	return executeAction(st, service, action, p, base)
}

func executeAction(st *State, service, action string, p Params, base string) (any, error) {
	if provider, category, ok := strings.Cut(service, "."); ok && (provider == "azure" || provider == "gcp") {
		if category == "aks" && provider == "azure" || category == "gke" && provider == "gcp" {
			return kubeAction(st, provider, action, p)
		}
		return cloudAction(st, provider, category, action, p)
	}
	switch service {
	case "eks":
		return kubeAction(st, "aws", action, p)
	case "s3":
		return s3Action(st, action, p)
	case "sqs":
		return sqsAction(st, action, p, base)
	case "sns":
		return snsAction(st, action, p)
	case "dynamodb":
		return dynamoAction(st, action, p)
	default:
		return learningAction(st, service, action, p)
	}
}

func unsupported(action string) error {
	return &APIError{"NotImplemented", "Operation or parameter not simulated: " + action, 501}
}

func only(p Params, keys ...string) error {
	for key := range p {
		found := false
		for _, k := range keys {
			if key == k {
				found = true
				break
			}
		}
		if !found {
			return unsupported(key)
		}
	}
	return nil
}

func s3Action(st *State, action string, p Params) (any, error) {
	name, key := text(p, "Bucket"), text(p, "Key")
	bucket, exists := st.Buckets[name]
	switch action {
	case "ListBuckets":
		names := make([]string, 0, len(st.Buckets))
		for n := range st.Buckets {
			names = append(names, n)
		}
		sort.Strings(names)
		return map[string]any{"Buckets": names}, nil
	case "CreateBucket":
		if name == "api" || name == "console" || name == "healthz" {
			return nil, invalid("Name reserved by the simulator: " + name)
		}
		if !bucketName.MatchString(name) || strings.Contains(name, "..") || strings.Contains(name, ".-") || strings.Contains(name, "-.") {
			return nil, invalid("Bucket: use 3-63 lowercase letters, numbers, dots or hyphens")
		}
		if !exists {
			st.Buckets[name] = map[string]Object{}
		}
		return map[string]any{"Location": "/" + name}, nil
	}
	if !exists {
		return nil, &APIError{"NoSuchBucket", "Bucket does not exist: " + name, 404}
	}
	switch action {
	case "HeadBucket":
		return map[string]any{}, nil
	case "DeleteBucket":
		if len(bucket) != 0 {
			return nil, &APIError{"BucketNotEmpty", "The bucket contains objects", 409}
		}
		delete(st.Buckets, name)
	case "PutObject":
		if key == "" {
			return nil, invalid("Key is required")
		}
		data, ok := p["Data"].([]byte)
		if !ok {
			data = []byte(text(p, "Body"))
		}
		sum := md5.Sum(data)
		contentType := text(p, "ContentType")
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		o := Object{Data: data, ContentType: contentType, ETag: `"` + hex.EncodeToString(sum[:]) + `"`, Modified: time.Now().UTC()}
		bucket[key] = o
		record(st, "s3", action, map[string]any{"Bucket": name, "Key": key})
		return map[string]any{"ETag": o.ETag}, nil
	case "GetObject", "HeadObject":
		o, ok := bucket[key]
		if !ok {
			return nil, &APIError{"NoSuchKey", "Object does not exist: " + key, 404}
		}
		return o, nil
	case "DeleteObject":
		delete(bucket, key)
	case "ListObjectsV2":
		type entry struct {
			Key          string
			Size         int
			ETag         string
			LastModified time.Time
		}
		items := []entry{}
		keys := make([]string, 0, len(bucket))
		for k := range bucket {
			if strings.HasPrefix(k, text(p, "Prefix")) {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			o := bucket[k]
			items = append(items, entry{k, len(o.Data), o.ETag, o.Modified})
		}
		return map[string]any{"Name": name, "Contents": items, "KeyCount": len(items), "IsTruncated": false}, nil
	default:
		return nil, unsupported(action)
	}
	return map[string]any{}, nil
}

func enqueue(q *Queue, body string, delay int) string {
	messageID := id("msg-")
	q.Messages = append(q.Messages, &Message{ID: messageID, Body: body, VisibleAt: time.Now().Add(time.Duration(delay) * time.Second).UnixMilli()})
	return messageID
}

func sqsAction(st *State, action string, p Params, base string) (any, error) {
	allowed := map[string][]string{
		"CreateQueue": {"QueueName", "Attributes"}, "ListQueues": {"QueueNamePrefix"},
		"GetQueueUrl": {"QueueName"}, "DeleteQueue": {"QueueUrl"}, "PurgeQueue": {"QueueUrl"},
		"SendMessage":             {"QueueUrl", "MessageBody", "DelaySeconds"},
		"ReceiveMessage":          {"QueueUrl", "MaxNumberOfMessages", "VisibilityTimeout", "WaitTimeSeconds", "AttributeNames", "MessageSystemAttributeNames"},
		"DeleteMessage":           {"QueueUrl", "ReceiptHandle"},
		"ChangeMessageVisibility": {"QueueUrl", "ReceiptHandle", "VisibilityTimeout"},
		"GetQueueAttributes":      {"QueueUrl", "AttributeNames"},
	}
	keys, ok := allowed[action]
	if !ok {
		return nil, unsupported(action)
	}
	if err := only(p, keys...); err != nil {
		return nil, err
	}
	name := queueName(p)
	switch action {
	case "CreateQueue":
		name = text(p, "QueueName")
		if !resourceName.MatchString(name) {
			return nil, invalid("QueueName: use 1-80 letters, numbers, hyphens or underscores; FIFO is not supported")
		}
		attrs := obj(p, "Attributes")
		if err := only(attrs, "VisibilityTimeout"); err != nil {
			return nil, err
		}
		timeout := number(attrs, "VisibilityTimeout", 30)
		if timeout < 0 || timeout > 43200 {
			return nil, invalid("VisibilityTimeout must be between 0 and 43200")
		}
		if q, exists := st.Queues[name]; exists {
			if q.Visibility != timeout {
				return nil, &APIError{"QueueNameExists", "The queue already exists with different attributes", 400}
			}
		} else {
			st.Queues[name] = &Queue{Name: name, Visibility: timeout, Messages: []*Message{}}
		}
		return map[string]any{"QueueUrl": queueURL(base, name)}, nil
	case "ListQueues":
		urls := []string{}
		for n := range st.Queues {
			if strings.HasPrefix(n, text(p, "QueueNamePrefix")) {
				urls = append(urls, queueURL(base, n))
			}
		}
		sort.Strings(urls)
		return map[string]any{"QueueUrls": urls}, nil
	case "GetQueueUrl":
		name = text(p, "QueueName")
	}
	q, ok := st.Queues[name]
	if !ok {
		return nil, &APIError{"AWS.SimpleQueueService.NonExistentQueue", "Queue does not exist: " + name, 400}
	}
	switch action {
	case "GetQueueUrl":
		return map[string]any{"QueueUrl": queueURL(base, name)}, nil
	case "DeleteQueue":
		delete(st.Queues, name)
	case "PurgeQueue":
		q.Messages = []*Message{}
	case "SendMessage":
		body := text(p, "MessageBody")
		delay := number(p, "DelaySeconds", 0)
		if body == "" || len(body) > 262144 || delay < 0 || delay > 900 {
			return nil, invalid("MessageBody must contain 1-262144 bytes and DelaySeconds must be 0-900")
		}
		messageID := enqueue(q, body, delay)
		sum := md5.Sum([]byte(body))
		record(st, "sqs", action, name)
		return map[string]any{"MessageId": messageID, "MD5OfMessageBody": hex.EncodeToString(sum[:])}, nil
	case "ReceiveMessage":
		max := number(p, "MaxNumberOfMessages", 1)
		visibility := number(p, "VisibilityTimeout", q.Visibility)
		wait := number(p, "WaitTimeSeconds", 0)
		if wait != 0 {
			return nil, unsupported("long polling; use WaitTimeSeconds=0")
		}
		if max < 1 || max > 10 || visibility < 0 || visibility > 43200 {
			return nil, invalid("MaxNumberOfMessages must be 1-10; VisibilityTimeout 0-43200")
		}
		messages := []map[string]any{}
		now := time.Now().UnixMilli()
		for _, m := range q.Messages {
			if m.VisibleAt > now {
				continue
			}
			m.Receipt = id("receipt-")
			m.Received++
			m.VisibleAt = now + int64(visibility)*1000
			sum := md5.Sum([]byte(m.Body))
			messages = append(messages, map[string]any{
				"MessageId": m.ID, "Body": m.Body, "ReceiptHandle": m.Receipt,
				"MD5OfBody":  hex.EncodeToString(sum[:]),
				"Attributes": map[string]string{"ApproximateReceiveCount": strconv.Itoa(m.Received)},
			})
			if len(messages) == max {
				break
			}
		}
		return map[string]any{"Messages": messages}, nil
	case "DeleteMessage", "ChangeMessageVisibility":
		receipt := text(p, "ReceiptHandle")
		for i, m := range q.Messages {
			if receipt != "" && m.Receipt == receipt {
				if action == "DeleteMessage" {
					q.Messages = append(q.Messages[:i], q.Messages[i+1:]...)
				} else {
					seconds := number(p, "VisibilityTimeout", -1)
					if seconds < 0 || seconds > 43200 {
						return nil, invalid("VisibilityTimeout must be 0-43200")
					}
					m.VisibleAt = time.Now().Add(time.Duration(seconds) * time.Second).UnixMilli()
				}
				return map[string]any{}, nil
			}
		}
		return nil, &APIError{"ReceiptHandleIsInvalid", "ReceiptHandle is invalid or was replaced by another receive", 400}
	case "GetQueueAttributes":
		visible, hidden := 0, 0
		for _, m := range q.Messages {
			if m.VisibleAt <= time.Now().UnixMilli() {
				visible++
			} else {
				hidden++
			}
		}
		all := map[string]string{
			"QueueArn": arn("sqs", name), "VisibilityTimeout": strconv.Itoa(q.Visibility),
			"ApproximateNumberOfMessages":           strconv.Itoa(visible),
			"ApproximateNumberOfMessagesNotVisible": strconv.Itoa(hidden),
		}
		selected := map[string]string{}
		if requested, ok := p["AttributeNames"].([]any); ok {
			for _, a := range requested {
				if a == "All" {
					selected = all
					break
				}
				k, ok := a.(string)
				if !ok || all[k] == "" {
					return nil, unsupported(fmt.Sprint(a))
				}
				selected[k] = all[k]
			}
		}
		return map[string]any{"Attributes": selected}, nil
	}
	return map[string]any{}, nil
}

func snsAction(st *State, action string, p Params) (any, error) {
	allowed := map[string][]string{
		"CreateTopic": {"Name"}, "ListTopics": {}, "DeleteTopic": {"TopicArn"},
		"Subscribe":                {"TopicArn", "Protocol", "Endpoint", "ReturnSubscriptionArn"},
		"ListSubscriptionsByTopic": {"TopicArn"}, "Unsubscribe": {"SubscriptionArn"},
		"Publish": {"TopicArn", "Message", "Subject"},
	}
	keys, ok := allowed[action]
	if !ok {
		return nil, unsupported(action)
	}
	if err := only(p, keys...); err != nil {
		return nil, err
	}
	topicARN := text(p, "TopicArn")
	switch action {
	case "CreateTopic":
		name := text(p, "Name")
		if !resourceName.MatchString(name) {
			return nil, invalid("Invalid Name; FIFO is not supported")
		}
		topicARN = arn("sns", name)
		if _, ok := st.Topics[topicARN]; !ok {
			st.Topics[topicARN] = &Topic{Name: name, Subscriptions: map[string]string{}}
		}
		return map[string]any{"TopicArn": topicARN}, nil
	case "ListTopics":
		topics := []map[string]string{}
		names := make([]string, 0, len(st.Topics))
		for name := range st.Topics {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			topics = append(topics, map[string]string{"TopicArn": name})
		}
		return map[string]any{"Topics": topics}, nil
	case "Unsubscribe":
		for _, topic := range st.Topics {
			delete(topic.Subscriptions, text(p, "SubscriptionArn"))
		}
		return map[string]any{}, nil
	}
	topic, ok := st.Topics[topicARN]
	if !ok {
		return nil, missing("Topic", topicARN)
	}
	switch action {
	case "DeleteTopic":
		delete(st.Topics, topicARN)
	case "Subscribe":
		if text(p, "Protocol") != "sqs" {
			return nil, unsupported("only Protocol=sqs subscriptions")
		}
		name := strings.TrimPrefix(text(p, "Endpoint"), arn("sqs", ""))
		if _, ok := st.Queues[name]; !ok {
			return nil, missing("Target queue (use its ARN)", name)
		}
		for sub, queue := range topic.Subscriptions {
			if queue == name {
				return map[string]any{"SubscriptionArn": sub}, nil
			}
		}
		sub := topicARN + ":" + id("")
		topic.Subscriptions[sub] = name
		return map[string]any{"SubscriptionArn": sub}, nil
	case "ListSubscriptionsByTopic":
		items := []map[string]string{}
		for sub, queue := range topic.Subscriptions {
			items = append(items, map[string]string{"SubscriptionArn": sub, "TopicArn": topicARN, "Protocol": "sqs", "Endpoint": arn("sqs", queue), "Owner": account})
		}
		return map[string]any{"Subscriptions": items}, nil
	case "Publish":
		message := text(p, "Message")
		if message == "" || len(message) > 262144 {
			return nil, invalid("Message must contain 1-262144 bytes")
		}
		messageID := id("sns-")
		envelope, _ := json.Marshal(map[string]any{
			"Type": "Notification", "MessageId": messageID, "TopicArn": topicARN,
			"Message": message, "Timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		})
		for _, queue := range topic.Subscriptions {
			if q, ok := st.Queues[queue]; ok {
				enqueue(q, string(envelope), 0)
			}
		}
		record(st, "sns", action, topicARN)
		return map[string]any{"MessageId": messageID}, nil
	}
	return map[string]any{}, nil
}
