# Cloud Dojo

An educational **AWS, Microsoft Azure and Google Cloud** simulator written in
**Go**, with an English web console, HTTP API, persistent state, 30 services and
30 infrastructure labs. English is the default language for the console, lab
instructions, generated command comments and documentation.
No external Go dependencies, cloud accounts, Docker, installed Kubernetes or
real cloud resources are required.

The console uses a compact, Linear-inspired workspace design aligned with
Kube Commander: neutral dark surfaces, a violet accent, provider tabs, lab
list rows and a command workbench. It adapts to desktop and mobile widths.

The [static product website](docs/index.html) and [start guide](docs/guide.html)
use the matching Kube Commander-inspired Linear layout. They do not run labs or
connect to localhost APIs: the simulator must run on your own machine.

**This is not a complete provider replica or a replacement for LocalStack,
Azurite or official emulators.** It implements a specific AWS CLI/SDK-compatible
subset of S3, SQS, SNS and DynamoDB. Other services, including EKS/AKS/GKE, expose
an educational API only. There is no native `az`, `gcloud`, `kubectl` or
Azure/GCP SDK compatibility.

## Getting started

With Go 1.23 or later:

```sh
git clone https://github.com/asancheza/cloud-dojo.git
cd cloud-dojo
go run ./cmd/awslab
```

Open <http://127.0.0.1:4566/console/>.

To build and run without Go installed at runtime:

```sh
go build -o bin/awslab ./cmd/awslab
./bin/awslab
```

Options:

```sh
./bin/awslab -addr 127.0.0.1:4566 -data data/state.json
```

Only loopback listen addresses are accepted. `Ctrl+C` shuts down the server.
State is saved after every change using a temporary file and atomic rename.
If saving fails, the operation does not change the in-memory state. A corrupt
state file prevents startup; it is never silently discarded.

The data path is relative to the directory where you start the server. Use
**one process per state file**, even when using different ports. For a fresh
sandbox, use a different `-data` file instead of deleting your exercises.

## Three cloud workspaces

The **AWS / Microsoft Azure / Google Cloud** tabs switch navigation, service
catalogs, labs, counters, visible state and guides. Resources and clusters are
separated by provider: identically named buckets or collections in different
clouds do not share content. Legacy links such as `#labs` still open AWS.

| Workspace | Services | Labs |
|---|---|---|
| AWS (`#aws/home`) | S3, SQS, SNS, DynamoDB, Lambda, IAM, VPC, EC2, RDS, CloudWatch, EventBridge, EKS | 9 fundamentals + 5 EKS |
| Azure (`#azure/home`) | Blob Storage, Service Bus, Cosmos DB, Virtual Network, Virtual Machines, Functions, identity/local RBAC, Monitor, AKS | 3 fundamentals + 5 AKS |
| Google Cloud (`#gcp/home`) | Cloud Storage, Pub/Sub, Firestore, VPC Network, Compute Engine, Cloud Functions, local IAM, Cloud Logging, GKE | 3 fundamentals + 5 GKE |

This is educational logical separation, **not an authentication boundary**.
All three workspaces share a process and state file; `/api/state` returns all
providers. Do not enter real credentials or sensitive data. Existing resource
names and user-created content are preserved, not translated.

## Learning path: hands-on infrastructure

In **Infrastructure labs**, open a lab and click **Start / resume lab**.
This only creates a guide and progress record: **it does not provision
infrastructure**. All 30 labs begin with manually creating/configuring their
resources, including networks, subnets, clusters and initial data.

Only the current step is shown. Copy its command, run it in your terminal, then
click **Check step**. Verification does not execute the command for you: it
requires an observed successful operation with the step's parameters, checks
expected results when specified, and confirms that the resulting state changes
are still present. Clicking the button cannot skip a step.
Returned IDs are incorporated into subsequent commands after verification.
Completing the steps also runs the scenario's final-state checks.

Each step includes **View CLI command / API call**, a format selector and a
**Copy** button:

- S3, SQS, SNS and DynamoDB: real AWS CLI v2 and Python/boto3 against the local
  endpoint, plus educational HTTP alternatives. Install a recent boto3 with
  `python3 -m pip install boto3`; each example configures the endpoint, dummy
  credentials and checksums. CLI examples require the terminal setup shown
  in the lab.
- Other AWS services, EKS/AKS/GKE, Azure and Google Cloud: `curl` and Python 3
  with `urllib.request`, explicitly labeled **educational API, not native API**.
  No invented `aws eks`, `az`, `gcloud` or incompatible SDK calls.

Examples contain the current step's parameters and IDs for your server,
including when resuming an existing lab. S3 CLI examples use isolated temporary
files for uploads/downloads and remove them on exit; GetObject prints the
downloaded content.

**Run each step once and verify it before continuing**: publishing or receiving
again changes the exercise. Progress and observed executions survive restarts.
You can start multiple labs and return to a pending step without deleting
resources. Read-only operations must also be executed; existing resources alone
do not satisfy them. Resumed labs use current English step labels without
changing saved command parameters or progress.

Resources from previous labs or the playground are not deleted. An occupied
name can cause a conflict; use another `-data` file for a completely fresh
environment. Copied commands have their normal write effects, including
overwrites and deletions.

YAML blueprints are educational documents, **not executable CloudFormation
templates** or manifests to apply with kubectl. There is no Terraform integration.

Guided-mode API: `POST /api/labs/start` and `POST /api/labs/verify`, both with
`{"ID":"storage"}`. Responses include `completed`, `total`, `finished` and the
current `step` with `examples`. `verification.passed` indicates successful step
verification; final `passed` indicates that all final checks currently pass.

`/api/labs/deploy` remains a **legacy automatic mode** for demos and compatibility.
The console does not use it, and it does not replace guided-mode commands.

### 1. Web application and private database

```text
VPC 10.42.0.0/16
  |
  +-- Web subnet   10.42.1.0/24 [public]
  |     +-- EC2 t3.micro
  |
  +-- Data subnet  10.42.2.0/24 [private]
        +-- RDS postgres (educational JSON collection)
```

Practice CIDR, non-overlapping subnets, resource relationships and tier
separation. Insert a record, stop EC2, observe logical connectivity failure,
then restart the instance.

In AWS, a public subnet needs a route to an Internet Gateway; a label does not
provide internet access. This simulator creates no real networks, machines or
database engines. `CheckConnection` only evaluates a `running` instance and a
shared VPC: **it is not a full connectivity assessment**. It does not model
routes, ports, SGs or NACLs.

### 2. Decoupled orders

```text
OrderCreated event
  -> EventBridge [source=shop.orders]
  -> SQS lab-orders               automatic delivery
  -> Lambda echo                  manual invocation
  -> DynamoDB lab-orders          manual write
  -> S3 lab-orders-archive         manual archival
```

Learn routing, buffering, visibility, NoSQL keys and idempotency. EventBridge
really delivers to the local target; **there is no SQS-to-Lambda event-source
mapping**, and Lambda does not write to DynamoDB/S3 automatically. Run these
steps individually to understand the consumer's responsibilities.

Receiving does not acknowledge a message. As an extension, copy the
`ReceiptHandle` from `ReceiveMessage` and call `DeleteMessage` in the playground.
The delivered-event check observes the current backlog, not historical
delivery: deleting the message changes that check.

### 3. Fan-out and permissions

```text
Publisher -> SNS lab-notifications
               +-> SQS lab-billing
               +-> SQS lab-shipping

IAM: independent Allow / Deny simulation
```

Publish a notification and read it from both queues. Compare `allowed`,
`explicitDeny` and `implicitDeny`. Real AWS queue policies must allow SNS
delivery; this simulator does not require them.
**The IAM evaluator does not protect direct endpoints.**

### More labs

Each lab has its own resources and can be resumed without recreating them.
The guide includes a blueprint, limitations, commands and state checks.

| Lab | What you build and practice |
|---|---|
| 4. Files, prefixes and copies in S3 (`storage`) | Two buckets; prefix-based writes, an initial manual copy, overwrites, content/ETag comparison and temporary-object cleanup. Not replication or versioning. |
| 5. Multitenant catalog with DynamoDB (`catalog`) | A `lab-catalog` table with HASH `tenant` and RANGE `sku`. The same product in two tenants, PutItem replacement and deletion by complete key. The tenant key does not enforce security isolation. |
| 6. Redelivery and visibility in SQS (`queues`) | A dedicated queue with two jobs. Immediate redelivery with zero visibility, rotating receipts and temporarily invisible messages. Steps leave messages unacknowledged for inspection. |
| 7. Selective event routing (`routing`) | Two queues and three rules: approved payments, cancelled payments and auditing through Lambda echo. Compare other sources, unknown types and multiple matches. |
| 8. Two VPCs and logical isolation (`isolation`) | Two VPCs with subnets and instances, and RDS in one VPC. Compare local/external logical connectivity and recovery after stopping EC2. Not real connectivity or peering. |
| 9. Functions, logs and metrics (`observability`) | Lambda sum and uppercase, results in logs and a manually published metric. Observe that PutMetric replaces the latest value rather than accumulating it. |

To deploy automatically through the legacy API, use the lab ID, for example.
This **does not advance guided-mode steps**:

```sh
curl -sS http://127.0.0.1:4566/api/labs/deploy \
  -H 'Content-Type: application/json' -d '{"ID":"routing"}'
```

The names `lab-storage-assets`, `lab-storage-backup`, `lab-catalog`, `lab-queues`,
`lab-routing-paid`, `lab-routing-cancelled` and the metric
`Lab/Observability/OrdersProcessed` must be available before the lab's first
legacy deployment. Collisions return an error without adopting or modifying
existing resources. Exercises can coexist in one sandbox.

In the SQS lab, run the subsequent receive within 60 seconds to observe
`Messages: []`; after that, messages become visible again. Final checks use
current receipts and delivery counters, not exact timing. DeleteMessage removes
the job and deliberately changes backlog checks.

## Advanced Kubernetes: EKS, AKS and GKE

Select a cloud and filter labs by **Advanced Kubernetes**. Each provider has five
exercises with dedicated resources, reference blueprints, commands and expected
results that are compared with observed responses.

| Suffix | Content |
|---|---|
| `basics` | Cluster, node group, CPU/memory requests, Deployment, pods and ClusterIP/LoadBalancer Services. |
| `scaling` | HPA with supplied load, Pending replicas due to insufficient capacity, autoscaler and manual node scale-down. |
| `debugging` | InsufficientCPU, CrashLoopBackOff, ImagePullBackOff, readiness, diagnosis and recovery. |
| `networking` | Selectors, targetPort, Ready endpoints, default deny, additive ingress rules and a logical Ingress controller. |
| `identity` | Namespace + ServiceAccount, local policy, implicit/explicit denial and enforced access to simulated objects and documents. |

Use the `eks-`, `aks-` and `gke-` prefixes, for example `eks-scaling`,
`aks-networking` and `gke-identity`. All three reuse a shared Kubernetes model;
they do not reproduce the full operational differences between EKS, AKS and GKE.

**No real containers or Kubernetes run.** The scheduler reserves requests in
millicores/MiB and rebuilds a deterministic first-fit assignment. Failed pods
still reserve capacity. Services include only Ready pods in the correct
namespace with matching selectors and targetPorts.

`SetLoad` manually supplies CPU utilization as a percentage of the request.
`RunHPA` calculates `ceil(replicas * CPU / target)` and applies min/max limits;
there is no automatic control loop, tolerance or stabilization window.
`RunAutoscaler` only adds nodes when enabled and when a Pending pod fits the
node type, up to MaxSize. Use `ScaleNodeGroup` to reduce node count.

NetworkPolicies only model ingress by namespace and pod port. No real traffic,
egress, CNI, TLS, DNS or load balancers. Endpoints deliberately end in `.invalid`
and cannot be browsed.

`BindIdentity` associates a same-provider policy/role with a namespace and
ServiceAccount. **Only `WorkloadRequest` enforces those permissions**, deriving
the action and resource from the requested operation. `CheckWorkloadAccess`
explains the decision without accessing data. Direct endpoints remain
unauthenticated; no OIDC, IRSA, STS, Pod Identity or real federation is configured.

## Azure and Google Cloud: fundamentals and API

Each includes network/VM, fan-out with two subscriptions and a manual
function -> document -> object workflow. IDs:
`azure-network`, `azure-events`, `azure-data`,
`gcp-network`, `gcp-events`, `gcp-data`.

```sh
# Educational Blob Storage, not Azure REST/ARM:
curl -sS http://127.0.0.1:4566/api/execute \
  -H 'Content-Type: application/json' \
  -d '{"service":"azure.storage","action":"CreateContainer","params":{"Container":"my-storage"}}'

# Educational Cloud Storage, not GCS REST:
curl -sS http://127.0.0.1:4566/api/execute \
  -H 'Content-Type: application/json' \
  -d '{"service":"gcp.storage","action":"CreateBucket","params":{"Bucket":"my-storage"}}'

# Start the simulated GKE guide without provisioning resources:
curl -sS http://127.0.0.1:4566/api/labs/start \
  -H 'Content-Type: application/json' -d '{"ID":"gke-basics"}'
```

Services are `azure.storage`, `azure.servicebus`, `azure.cosmos`, `azure.network`,
`azure.compute`, `azure.functions`, `azure.identity`, `azure.monitor`, `azure.aks`;
and `gcp.storage`, `gcp.pubsub`, `gcp.firestore`, `gcp.network`, `gcp.compute`,
`gcp.functions`, `gcp.iam`, `gcp.logging`, `gcp.gke`. The playground provides
editable operations and parameters for each service.

Blob Storage and Cloud Storage share the educational object engine. Cosmos DB
and Firestore share a collection/ID/JSON-document model: no SQL, partitions,
RUs, queries, indexes, rules or transactions. Networks share a simplified CIDR
model; a real GCP VPC is global with regional subnets. Functions only execute
built-in handlers.

Service Bus and Pub/Sub retain an independent copy per subscription and deliver
one message per receive. There is a fixed 30-second lock/ack deadline:
acknowledge with `CompleteMessage` + `LockToken` or `Acknowledge` + `AckId`.
Receipts expire and change on redelivery; acknowledging one subscription does
not delete another's copy. Azure also supports direct queues using `Queue`.
No filters, sessions, ordering, DLQ or automatic triggers.

Roles use local Allow/Deny rules, not complete Azure RBAC or Google IAM.
Local resources use `storage/<name>/<key>` or `documents/<collection>/<id>`,
not real provider resource IDs.

## AWS CLI: safe practice setup

Use a dedicated terminal, dummy values and **always** `--endpoint-url`.
There is no need to run `aws configure` or change your real profile.

```sh
export AWS_ACCESS_KEY_ID=test
export AWS_SECRET_ACCESS_KEY=test
unset AWS_SESSION_TOKEN AWS_PROFILE AWS_DEFAULT_PROFILE
export AWS_DEFAULT_REGION=us-east-1
export AWS_EC2_METADATA_DISABLED=true
export AWS_REQUEST_CHECKSUM_CALCULATION=when_required
export AWS_RESPONSE_CHECKSUM_VALIDATION=when_required
export AWS_PAGER=""
```

Checksum settings avoid `aws-chunked` streaming, which this simulator does not
implement. `Content-MD5` is checked when supplied. SigV4 signatures and
credentials are not verified. The logical region is `us-east-1` and the account
is `000000000000`; resources are not isolated by region or account.

### S3: store and retrieve

```sh
aws --endpoint-url http://127.0.0.1:4566 s3api create-bucket --bucket my-demo
printf 'Hello local AWS\n' > /tmp/awslab-hello.txt
aws --endpoint-url http://127.0.0.1:4566 s3api put-object \
  --bucket my-demo --key docs/hello.txt --body /tmp/awslab-hello.txt
aws --endpoint-url http://127.0.0.1:4566 s3api list-objects-v2 \
  --bucket my-demo --prefix docs/
aws --endpoint-url http://127.0.0.1:4566 s3api get-object \
  --bucket my-demo --key docs/hello.txt /tmp/awslab-download.txt
```

Use `s3api`, not high-level `aws s3 sync/cp`, which may require additional
operations. Empty a bucket before deleting it.

### SQS: receive and acknowledge work

```sh
aws --endpoint-url http://127.0.0.1:4566 sqs create-queue --queue-name jobs
aws --endpoint-url http://127.0.0.1:4566 sqs send-message \
  --queue-url http://127.0.0.1:4566/000000000000/jobs \
  --message-body '{"order":1}'
aws --endpoint-url http://127.0.0.1:4566 sqs receive-message \
  --queue-url http://127.0.0.1:4566/000000000000/jobs \
  --visibility-timeout 30

# Replace RECEIPT with the ReceiptHandle from the previous response.
aws --endpoint-url http://127.0.0.1:4566 sqs delete-message \
  --queue-url http://127.0.0.1:4566/000000000000/jobs \
  --receipt-handle RECEIPT
```

`ReceiveMessage` hides a message; it does not delete it. Receiving after its
timeout generates another receipt handle. Visibility state survives restarts.

### SNS: fan out to a queue

```sh
aws --endpoint-url http://127.0.0.1:4566 sns create-topic --name notifications
aws --endpoint-url http://127.0.0.1:4566 sns subscribe \
  --topic-arn arn:aws:sns:us-east-1:000000000000:notifications \
  --protocol sqs \
  --notification-endpoint arn:aws:sqs:us-east-1:000000000000:jobs
aws --endpoint-url http://127.0.0.1:4566 sns publish \
  --topic-arn arn:aws:sns:us-east-1:000000000000:notifications \
  --message 'Order confirmed'
```

Receive from `jobs`: the body is a JSON envelope with `Type=Notification`,
`TopicArn`, `MessageId`, `Timestamp` and the original `Message` field.

### DynamoDB: keys and documents

```sh
aws --endpoint-url http://127.0.0.1:4566 dynamodb create-table \
  --table-name users --billing-mode PAY_PER_REQUEST \
  --attribute-definitions AttributeName=id,AttributeType=S \
  --key-schema AttributeName=id,KeyType=HASH
aws --endpoint-url http://127.0.0.1:4566 dynamodb put-item \
  --table-name users --item '{"id":{"S":"u-001"},"name":{"S":"Ada"}}'
aws --endpoint-url http://127.0.0.1:4566 dynamodb get-item \
  --table-name users --key '{"id":{"S":"u-001"}}'
aws --endpoint-url http://127.0.0.1:4566 dynamodb scan --table-name users
```

### SDK

Set your SDK's `endpoint`/`BaseEndpoint` to `http://127.0.0.1:4566`,
region to `us-east-1`, static credentials to `test/test` and **S3 path-style**.
Disable optional checksums and limit calls to the following supported operations.
Universal compatibility across all SDK versions is not guaranteed.

## Available operations

| Service | Interface and operations |
|---|---|
| S3 | Path-style REST XML: CreateBucket, ListBuckets, HeadBucket, DeleteBucket, PutObject, GetObject, HeadObject, DeleteObject, ListObjectsV2 (`prefix`, `encoding-type=url`). |
| SQS | AWS JSON `AmazonSQS.*`: CreateQueue, ListQueues, GetQueueUrl, DeleteQueue, PurgeQueue, SendMessage, ReceiveMessage, DeleteMessage, ChangeMessageVisibility, GetQueueAttributes. |
| SNS | AWS Query XML: CreateTopic, ListTopics, DeleteTopic, Subscribe (SQS), Unsubscribe, ListSubscriptionsByTopic, Publish. |
| DynamoDB | AWS JSON `DynamoDB_20120810.*`: CreateTable, ListTables, DescribeTable, DeleteTable, PutItem, GetItem, DeleteItem, Scan. |
| VPC | Educational API: CreateVPC, CreateSubnet, List. |
| EC2 | Educational API: RunInstance, StartInstance, StopInstance, TerminateInstance, List. |
| RDS | Educational API: CreateDatabase, InsertRow, SelectRows, CheckConnection, List. |
| Lambda | Educational API: CreateFunction, Invoke, List. Built-in `echo`, `uppercase`, `sum` handlers. |
| IAM | Educational API: CreatePolicy, Simulate, List. Simplified statements with string fields. |
| CloudWatch | Educational API: Metrics, Logs, PutMetric. |
| EventBridge | Educational API: PutRule, PutEvent, List. Exact Source/DetailType filters; SQS, SNS and Lambda targets. |
| EKS / AKS / GKE | Educational API: CreateCluster, List, DescribeCluster, CreateNodeGroup, ScaleNodeGroup, ApplyDeployment, GetPods, Diagnose, SetFailure, ApplyService, ApplyHPA, SetLoad, RunHPA, ConfigureAutoscaler, RunAutoscaler, ApplyNetworkPolicy, CheckConnection, ConfigureIngress, ApplyIngress, CheckIngress, BindIdentity, CheckWorkloadAccess, WorkloadRequest. |

### Educational API

The playground provides editable examples for each operation:

```sh
curl -sS http://127.0.0.1:4566/api/execute \
  -H 'Content-Type: application/json' \
  -d '{"service":"vpc","action":"CreateVPC","params":{"Name":"my-network","CIDR":"10.0.0.0/16"}}'

# Prepare the guide without infrastructure; returns the current step's command.
curl -sS http://127.0.0.1:4566/api/labs/start \
  -H 'Content-Type: application/json' -d '{"ID":"network"}'

# After running that command in your terminal, verify it and get the next step.
curl -sS http://127.0.0.1:4566/api/labs/verify \
  -H 'Content-Type: application/json' -d '{"ID":"network"}'

# Inspect final checks once you have created the resources.
curl -sS http://127.0.0.1:4566/api/labs/check \
  -H 'Content-Type: application/json' -d '{"ID":"network"}'
```

Other routes: `GET /healthz`, `GET /api/state`, `GET /api/labs`.
State includes base64 object bodies, messages and logs: **do not enter sensitive
information**. The console renders values as text, without interpreting resource HTML.

## Important limitations

- Requests are limited to 5 MiB. All state is held in memory and rewritten to
  one JSON file: suitable for small exercises, not real workloads.
- S3 has no multipart, presigned URLs, virtual-host, pagination, ACL, versioning,
  encryption or conditional/range requests. `api`, `console` and `healthz` are
  reserved bucket names. Listed creation dates are illustrative.
- Simplified standard SQS: no FIFO, legacy Query, batch, long polling, DLQ,
  redrive or message attributes. `WaitTimeSeconds` must be zero; CreateQueue
  only supports `VisibilityTimeout`; SendMessage supports `DelaySeconds`.
  GetQueueAttributes exposes ARN, visibility, visible and invisible message
  counts (the latter includes delayed messages).
- SNS only targets SQS, without filters, raw delivery, email, SMS, HTTP,
  signatures or retries. Deleted subscribers do not receive new messages.
- DynamoDB requires `PAY_PER_REQUEST`. Attribute types: S, N, B, BOOL, NULL, M,
  L; key types: S/N/B. No sets, Query, UpdateItem, indexes, expressions,
  conditions, transactions, TTL or streams. Scan does not paginate or enforce
  AWS result-size limits.
- Eventual consistency, latency, quotas, billing and all AWS error
  codes/validations are not reproduced. Recognized unsupported options are
  rejected; do not use this to certify production compatibility.
- No real machines, SQL, arbitrary code execution, SGs, routes or alarms.
  Kubernetes autoscaling is manual and simulated. Logs retain the
  **latest 200 global events** from instrumented operations, then filter by
  provider for CloudWatch, Azure Monitor and Cloud Logging. Activity in one
  cloud can evict older events from another. CloudWatch stores the latest metric
  value, not a time series; Azure/GCP counters are not real telemetry.
- Events are delivered synchronously. A target failure rolls back the entire
  local operation; AWS does not guarantee this cross-service atomicity.
- Loopback and Host/Origin checks reduce accidental exposure; **they are not
  authentication**. Do not expose the app through a proxy, tunnel or a port
  accessible to others. Real cloud credentials are neither used nor required.

## Development

### Static website and GitHub Pages

Preview the English website locally:

```sh
python3 -m http.server 4570 --bind 127.0.0.1 --directory docs
```

Open <http://127.0.0.1:4570/>. No build step, external assets or network calls
are required. Relative links support GitHub Pages project subpaths. The product
preview is a labeled static illustration, not an executable console.

The manual `.github/workflows/pages.yml` workflow deploys only `docs/`, never
simulator state. After selecting/creating a GitHub repository and pushing the
project, set **Settings > Pages > Build and deployment > Source** to
**GitHub Actions**, then run **Deploy documentation to GitHub Pages** from the
repository's default branch. A repository and successful deployment are required
before there is a public URL; GitHub Pages cannot host the Go simulator.

### Simulator checks

```sh
go test -race ./...
go vet ./...
node --check internal/lab/web/app.js

# With the server running and a recent AWS CLI v2 installed:
python3 scripts/smoke_cli.py
# Another port:
python3 scripts/smoke_cli.py --endpoint http://127.0.0.1:4567
```

The smoke test uses isolated dummy credentials/configuration, only accepts
loopback endpoints, creates uniquely named resources and cleans up its own
resources afterward.

```text
cmd/awslab/        entry point, flags and graceful shutdown
internal/lab/     transactional state, services and protocols
internal/lab/web/ embedded console, no external dependencies
scripts/          real AWS CLI smoke test
```

Not affiliated with Amazon Web Services, Microsoft Azure or Google Cloud.
