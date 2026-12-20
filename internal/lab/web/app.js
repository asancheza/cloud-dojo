"use strict";
const $ = id => document.getElementById(id);
let state = {}, catalog = [], selected = "s3", currentLab = null, provider = "aws", renderedProvider = null;
const providers={
  aws:{name:"AWS",network:"VPC",compute:"EC2",storage:"S3",first:"s3",description:"Build with S3, SQS, DynamoDB and EKS. Explore the fundamentals, then progress to scheduling, HPA, networking and workload identity.",disclaimer:"S3, SQS, SNS and DynamoDB partially support AWS CLI/SDK. EKS and other services use an educational API, with no real Kubernetes or cloud resources."},
  azure:{name:"Microsoft Azure",network:"VNet",compute:"VM",storage:"Blob",first:"storage",description:"Explore Blob Storage, Service Bus, Functions, Cosmos DB, VNet and AKS in an educational sandbox separate from AWS and Google Cloud.",disclaimer:"An educational Azure simulation, not a replica of ARM or real products. No Azure CLI, subscription, containers, Cosmos SQL, RUs or identity federation."},
  gcp:{name:"Google Cloud",network:"VPC",compute:"GCE",storage:"GCS",first:"storage",description:"Learn Cloud Storage, Pub/Sub, Cloud Functions, Firestore, VPC and GKE with dedicated Google Cloud resources and labs.",disclaimer:"An educational Google Cloud simulation. No gcloud, real project, containers, Firestore queries or real security rules. Global VPCs and regional subnets are simplified."}
};
const hrefFor=(page,cloud=provider)=>`#${cloud}/${page.includes(".")?page.split(".")[1]:page}`;
const providerLabs=()=>catalog.filter(lab=>(lab.provider||"aws")===provider);
const cloudData=(cloud=provider)=>state.Clouds?.[cloud]||{};
const firstCloud=(field,fallback="CREATE_RESOURCE_FIRST",cloud=provider)=>Object.values(cloudData(cloud)[field]||{})[0]?.ID||fallback;
const firstCloudName=(field,fallback,cloud=provider)=>Object.keys(cloudData(cloud)[field]||{})[0]||fallback;
const pretty = value => JSON.stringify(value, null, 2);
const qurl = name => `${location.origin}/000000000000/${name}`;
const arn = (service, name) => `arn:aws:${service}:us-east-1:000000000000:${name}`;
const first = (service, predicate = () => true) => Object.values(state.Resources?.[service] || {}).find(predicate)?.Id || "CREATE_RESOURCE_FIRST";
const firstName = (field, fallback) => Object.keys(state[field] || {})[0] || fallback;
function dynamoKey() {
  const table = state.Tables?.[firstName("Tables","users")];
  if (!table) return {id:{S:"u-001"}};
  return Object.fromEntries(table.Schema.map(key=>{
    const type=table.Attributes[key.AttributeName];
    return [key.AttributeName,{[type]:type==="N"?"1":type==="B"?"a2V5":"demo-001"}];
  }));
}
function subnetCIDR(cloud="aws") {
  const vpc=cloud==="aws"?Object.values(state.Resources?.vpc || {}).find(v=>v.Kind==="VPC"):Object.values(cloudData(cloud).Networks||{})[0];
  if(!vpc) return "10.0.1.0/24";
  const toNumber=ip=>ip.split(".").reduce((n,v)=>n*256+Number(v),0);
  const [ip,bits]=vpc.CIDR.split("/");
  const prefix=Math.max(Number(bits),24),size=2**(32-prefix),start=toNumber(ip),end=start+2**(32-Number(bits));
  const subnets=cloud==="aws"?Object.values(state.Resources?.vpc || {}).filter(v=>v.Kind==="Subnet" && v.VpcId===vpc.Id):Object.values(vpc.Subnets||{});
  const used=subnets.map(v=>{
    const [address,mask]=v.CIDR.split("/");return [toNumber(address),toNumber(address)+2**(32-Number(mask))];
  });
  for(let n=start;n<end;n+=size){
    if(!used.some(([a,b])=>n<b && n+size>a)){
      return `${[Math.floor(n/2**24)%256,Math.floor(n/2**16)%256,Math.floor(n/256)%256,n%256].join(".")}/${prefix}`;
    }
  }
  return "NO_FREE_ADDRESS_SPACE";
}
function functionPayload() {
  const fn=Object.values(state.Resources?.lambda || {})[0];
  return fn?.Handler==="sum"?[1,2,3]:fn?.Handler==="uppercase"?"Hello, Lambda":{message:"Hello, Lambda"};
}
const services = {
  s3: {name:"S3", category:"Object storage", icon:"S3", description:"Buckets, keys and objects: store files and retrieve them by name. An object is not a file on a shared disk.",
    limit:"Partial CLI/SDK, path-style REST XML. Small objects (requests up to 5 MiB). No multipart, versioning, permissions, ranges or encryption.",
    actions:() => ({
      CreateBucket:{Bucket:"my-first-bucket"}, ListBuckets:{},
      PutObject:{Bucket:firstName("Buckets","my-first-bucket"),Key:"hello.txt",Body:"Hello from my local cloud",ContentType:"text/plain"},
      ListObjectsV2:{Bucket:firstName("Buckets","my-first-bucket"),Prefix:""},
      GetObject:{Bucket:firstName("Buckets","my-first-bucket"),Key:"hello.txt"},
      HeadObject:{Bucket:firstName("Buckets","my-first-bucket"),Key:"hello.txt"},
      DeleteObject:{Bucket:firstName("Buckets","my-first-bucket"),Key:"hello.txt"},
      DeleteBucket:{Bucket:firstName("Buckets","my-first-bucket")}
    })},
  sqs: {name:"SQS",category:"Message queues",icon:"SQ",description:"Decouple producers and consumers. Receiving a message temporarily hides it; DeleteMessage acknowledges completed work.",
    limit:"AWS JSON compatible. Standard queues only; no long polling, batch, FIFO or DLQ. Delete using the latest receive ReceiptHandle.",
    actions:() => ({
      CreateQueue:{QueueName:"my-queue",Attributes:{VisibilityTimeout:"30"}}, ListQueues:{},
      SendMessage:{QueueUrl:qurl(firstName("Queues","my-queue")),MessageBody:'{"order":1}'},
      ReceiveMessage:{QueueUrl:qurl(firstName("Queues","my-queue")),MaxNumberOfMessages:1,VisibilityTimeout:30},
      DeleteMessage:{QueueUrl:qurl(firstName("Queues","my-queue")),ReceiptHandle:"PASTE_RECEIPT_HANDLE"},
      ChangeMessageVisibility:{QueueUrl:qurl(firstName("Queues","my-queue")),ReceiptHandle:"PASTE_RECEIPT_HANDLE",VisibilityTimeout:0},
      GetQueueAttributes:{QueueUrl:qurl(firstName("Queues","my-queue")),AttributeNames:["All"]},
      PurgeQueue:{QueueUrl:qurl(firstName("Queues","my-queue"))}, DeleteQueue:{QueueUrl:qurl(firstName("Queues","my-queue"))}
    })},
  sns: {name:"SNS",category:"Publish / subscribe",icon:"SN",description:"Distribute a notification to multiple consumers. Connect a topic to SQS queues to learn the fan-out pattern.",
    limit:"Query XML compatible. Existing SQS subscribers by ARN only. Each message arrives in a Notification envelope. Real policies are not required.",
    actions:() => ({
      CreateTopic:{Name:"my-notifications"}, ListTopics:{},
      Subscribe:{TopicArn:firstName("Topics",arn("sns","my-notifications")),Protocol:"sqs",Endpoint:arn("sqs",firstName("Queues","my-queue"))},
      Publish:{TopicArn:firstName("Topics",arn("sns","my-notifications")),Message:"A new order has arrived"},
      ListSubscriptionsByTopic:{TopicArn:firstName("Topics",arn("sns","my-notifications"))},
      Unsubscribe:{SubscriptionArn:"PASTE_SUBSCRIPTION_ARN"},
      DeleteTopic:{TopicArn:firstName("Topics",arn("sns","my-notifications"))}
    })},
  dynamodb: {name:"DynamoDB",category:"NoSQL database",icon:"DY",description:"Think in partition and sort keys. Store typed documents and retrieve an item by its complete key.",
    limit:"AWS JSON compatible. PAY_PER_REQUEST; HASH and RANGE keys. No indexes, Query, UpdateItem, expressions, conditions or pagination. Scan returns all items.",
    actions:() => ({
      CreateTable:{TableName:"users",BillingMode:"PAY_PER_REQUEST",KeySchema:[{AttributeName:"id",KeyType:"HASH"}],AttributeDefinitions:[{AttributeName:"id",AttributeType:"S"}]},
      ListTables:{}, DescribeTable:{TableName:firstName("Tables","users")},
      PutItem:{TableName:firstName("Tables","users"),Item:{name:{S:"Ada"},visits:{N:"1"},...dynamoKey()}},
      GetItem:{TableName:firstName("Tables","users"),Key:dynamoKey()},
      Scan:{TableName:firstName("Tables","users")},
      DeleteItem:{TableName:firstName("Tables","users"),Key:dynamoKey()},
      DeleteTable:{TableName:firstName("Tables","users")}
    })},
  lambda: {name:"Lambda",category:"Serverless functions",icon:"LA",description:"Learn the event -> function -> result model without managing servers. Inspect invocations in CloudWatch.",
    limit:"Educational API, not AWS CLI. Built-in echo, uppercase and sum handlers only. No ZIP files, containers or arbitrary code execution; no automatic SQS triggers.",
    actions:() => ({CreateFunction:{Name:"my-function",Handler:"echo"},List:{},Invoke:{Id:first("lambda"),Payload:functionPayload()}})},
  iam: {name:"IAM",category:"Identities and permissions",icon:"IA",description:"Experiment with least privilege: implicit denial, explicit permissions and Deny precedence.",
    limit:"Educational evaluator; only EKS WorkloadRequest enforces the policy. Direct endpoints remain unauthenticated. Simplified statements with Effect, Action and Resource strings. No users, roles, Conditions or SCPs.",
    actions:() => ({
      CreatePolicy:{Name:"s3-reader",Statements:[{Effect:"Allow",Action:"s3:GetObject",Resource:"arn:aws:s3:::demo/*"},{Effect:"Deny",Action:"s3:*",Resource:"arn:aws:s3:::demo/private/*"}]},
      List:{},Simulate:{Id:first("iam"),Action:"s3:GetObject",Resource:"arn:aws:s3:::demo/public/hello.txt"}
    })},
  vpc: {name:"VPC",category:"Networks and subnets",icon:"VP",description:"Design an IPv4 address space and divide it into non-overlapping subnets. Build the foundation of your architecture.",
    limit:"CIDR and relationship model, not a real network. public/private is an educational label; no routes, Internet Gateway, NAT, SGs or packet traffic.",
    actions:() => ({
      CreateVPC:{Name:"my-network",CIDR:"10.0.0.0/16"},
      CreateSubnet:{Name:"web-public",VpcId:first("vpc",v=>v.Kind==="VPC"),CIDR:subnetCIDR(),Access:"public"},List:{}
    })},
  ec2: {name:"EC2",category:"Virtual compute",icon:"EC",description:"Associate instances with subnets and practice the running -> stopped -> running -> terminated lifecycle.",
    limit:"Metadata and immediate transitions. No virtual machines, operating system, SSH, public IPs or disks. A terminated instance cannot be started.",
    actions:() => ({
      RunInstance:{Name:"web-server",SubnetId:first("vpc",v=>v.Kind==="Subnet"),InstanceType:"t3.micro"},List:{},
      StopInstance:{Id:first("ec2")},StartInstance:{Id:first("ec2")},TerminateInstance:{Id:first("ec2")}
    })},
  rds: {name:"RDS",category:"Relational data",icon:"RD",description:"Place the data tier in a subnet and explore its relationship with the application. Use JSON records to observe persistence.",
    limit:"NOT MySQL or PostgreSQL. Engine is metadata; InsertRow/SelectRows operate on a JSON collection without SQL or network connections. CheckConnection only checks the VPC and a running instance.",
    actions:() => ({
      CreateDatabase:{Name:"my-database",Engine:"postgres",SubnetId:first("vpc",v=>v.Kind==="Subnet")},List:{},
      InsertRow:{Id:first("rds"),Row:{id:1,name:"Ada"}},SelectRows:{Id:first("rds")},
      CheckConnection:{DatabaseId:first("rds"),InstanceId:first("ec2")}
    })},
  cloudwatch: {name:"CloudWatch",category:"Observability",icon:"CW",description:"Observe successful operation events and current-state counters. Publish a custom metric to understand namespaces and units.",
    limit:"Local log limited to 200 events and the latest value of each metric. No AWS CLI, time series, alarms, remote dashboards or configurable retention.",
    actions:() => ({Metrics:{},Logs:{},PutMetric:{Name:"Shop/OrdersProcessed",Value:1,Unit:"Count"}})},
  eventbridge: {name:"EventBridge",category:"Event bus",icon:"EB",description:"Route events by Source and DetailType to an SQS queue, an SNS topic or a built-in Lambda function.",
    limit:"Simplified exact matching; local targets and synchronous delivery. No AWS CLI, complex event patterns, custom buses, cron, retries or DLQ.",
    actions:() => ({
      PutRule:{Name:"new-orders",Source:"shop.orders",DetailType:"OrderCreated",TargetService:"sqs",Target:firstName("Queues","my-queue")},List:{},
      PutEvent:{Source:"shop.orders",DetailType:"OrderCreated",Detail:{orderId:"o-001",total:42}}
    })}
};

function kubeCatalog(cloud) {
  const managed={aws:"EKS",azure:"AKS",gcp:"GKE"}[cloud];
  return {name:managed,provider:cloud,category:"Managed Kubernetes",icon:managed.slice(0,2),
    description:"Control plane, node groups, scheduling, Services, HPA, diagnosis, networking and identity in a deterministic local model.",
    limit:"Not real Kubernetes or kubectl/CLI compatible. No containers run. CPU/memory is reserved capacity; load and failures are supplied manually. HPA and autoscaler only advance when invoked.",
    actions:()=>{
      const cluster=Object.values(state.Clusters||{}).find(c=>c.Provider===cloud);
      const ctx={ClusterId:cluster?.Id||"CREATE_CLUSTER_FIRST"},app={...ctx,Namespace:"apps"};
      const network=cloud==="aws"?Object.values(state.Resources?.vpc||{}).find(v=>v.Kind==="VPC"):Object.values(cloudData(cloud).Networks||{})[0];
      const subnetIds=cloud==="aws"?Object.values(state.Resources?.vpc||{}).filter(v=>v.Kind==="Subnet"&&v.VpcId===network?.Id).map(v=>v.Id):Object.keys(network?.Subnets||{});
      const bucket=cloud==="aws"?firstName("Buckets","demo"):firstCloudName("Storage","demo",cloud);
      const read=cloud==="aws"?"s3:GetObject":cloud==="azure"?"Microsoft.Storage/storageAccounts/blobServices/containers/blobs/read":"storage.objects.get";
      const resource=cloud==="aws"?`arn:aws:s3:::${bucket}/public/config.json`:`storage/${bucket}/public/config.json`;
      const target=cloud==="aws"?"s3":"storage",operation=cloud==="azure"?"GetBlob":"GetObject";
      return {
        CreateCluster:{Name:`my-${managed.toLowerCase()}`,NetworkId:network?.Id||network?.ID||"CREATE_NETWORK_FIRST",SubnetIds:subnetIds.slice(0,2)},
        List:{},DescribeCluster:ctx,
        CreateNodeGroup:{...ctx,Name:"workers",NodeCount:1,MinSize:1,MaxSize:3,CPUPerNode:2000,MemoryMiB:4096,MaxPods:20},
        ApplyDeployment:{...app,Name:"web",Replicas:2,Image:"lab/demo:v1",CPURequest:500,MemoryMiB:128,ContainerPort:8080,Labels:{app:"web"},ServiceAccount:"app-reader"},
        GetPods:app,Diagnose:app,
        ApplyService:{...app,Name:"web",Selector:{app:"web"},Port:80,TargetPort:8080,Type:"ClusterIP"},
        ScaleNodeGroup:{...ctx,NodeGroup:"workers",NodeCount:2},
        SetFailure:{...app,Deployment:"web",Failure:"CrashLoopBackOff"},
        ApplyHPA:{...app,Name:"web",Deployment:"web",MinReplicas:2,MaxReplicas:6,TargetCPU:50},
        SetLoad:{...app,Name:"web",CPUUtilization:200},RunHPA:{...app,Name:"web"},
        ConfigureAutoscaler:{...ctx,Enabled:true},RunAutoscaler:ctx,
        ApplyNetworkPolicy:{...app,Name:"allow-ingress",Selector:{app:"web"},AllowedNamespaces:["ingress-system"],AllowedPorts:[8080]},
        ConfigureIngress:{...ctx,Enabled:true},
        ApplyIngress:{...app,Name:"shop",Host:"shop.invalid",PathPrefix:"/",Service:"web",Port:80},
        CheckIngress:{...ctx,Host:"shop.invalid",Path:"/orders"},
        CheckConnection:{...app,FromNamespace:"apps",FromDeployment:"web",Service:"web",Port:80},
        BindIdentity:{...app,ServiceAccount:"app-reader",PolicyId:cloud==="aws"?first("iam"):firstCloud("Roles","CREATE_ROLE_FIRST",cloud)},
        CheckWorkloadAccess:{...app,Deployment:"web",Action:read,Resource:resource},
        WorkloadRequest:{...app,Deployment:"web",Service:target,Operation:operation,Params:{[cloud==="azure"?"Container":"Bucket"]:bucket,Key:"public/config.json"}}
      };
    }};
}
function cloudCatalog(cloud) {
  const azure=cloud==="azure";
  const storageField=azure?"Container":"Bucket";
  const storageName=()=>firstCloudName("Storage","my-storage",cloud);
  const docsName=()=>firstCloudName("Collections","documents",cloud);
  const queueName=()=>firstCloudName("Queues","jobs",cloud);
  const topicName=()=>firstCloudName("Topics","events",cloud);
  const subscription=()=>firstCloudName("Subscriptions","billing",cloud);
  const messageTarget=()=>azure&&!Object.keys(cloudData(cloud).Subscriptions||{}).length&&Object.keys(cloudData(cloud).Queues||{}).length?{Queue:queueName()}:{Subscription:subscription()};
  const read=azure?"Microsoft.Storage/storageAccounts/blobServices/containers/blobs/read":"storage.objects.get";
  const catalog={
    storage:{name:azure?"Blob Storage":"Cloud Storage",category:"Objects and containers",icon:azure?"BL":"CS",limit:"Shared educational object engine. No storage accounts, ARM, GCS REST, multipart, ACL, versioning or replication; not an emulation of the real service.",
      actions:()=>({
        [azure?"CreateContainer":"CreateBucket"]:{[storageField]:"my-storage"},
        [azure?"ListContainers":"ListBuckets"]:{},
        [azure?"PutBlob":"PutObject"]:{[storageField]:storageName(),Key:"docs/hello.txt",Body:"Hello from my local cloud",ContentType:"text/plain"},
        [azure?"GetBlob":"GetObject"]:{[storageField]:storageName(),Key:"docs/hello.txt"},
        [azure?"ListBlobs":"ListObjects"]:{[storageField]:storageName(),Prefix:"docs/"},
        [azure?"DeleteBlob":"DeleteObject"]:{[storageField]:storageName(),Key:"docs/hello.txt"}
      })},
    [azure?"servicebus":"pubsub"]:{name:azure?"Service Bus":"Pub/Sub",category:"Topics and subscriptions",icon:azure?"SB":"PS",limit:"Independent backlog per subscription; receipts and a fixed 30-second lock. No filters, sessions, FIFO, DLQ, networking or real delivery guarantees. Acknowledge with the latest receive receipt.",
      actions:()=>({
        ...(azure?{CreateQueue:{Name:"jobs"},SendMessage:{Queue:queueName(),Body:"direct job"}}:{}),
        CreateTopic:{Name:"events"},CreateSubscription:{Name:"billing",Topic:topicName()},Publish:{Topic:topicName(),Body:'{"orderId":"o-001"}'},
        [azure?"ReceiveMessage":"Pull"]:messageTarget(),
        [azure?"CompleteMessage":"Acknowledge"]:{...messageTarget(),[azure?"LockToken":"AckId"]:"PASTE_RECEIPT"},
        List:{}
      })},
    [azure?"cosmos":"firestore"]:{name:azure?"Cosmos DB":"Firestore",category:"JSON documents",icon:azure?"CO":"FS",limit:"Simplified collection/ID/JSON, not a replica of Cosmos DB or Firestore. No SQL, partition key, RUs, queries, indexes, security rules or transactions.",
      actions:()=>({CreateCollection:{Collection:"documents"},ListCollections:{},PutDocument:{Collection:docsName(),Id:"order-001",Document:{status:"new",total:42}},GetDocument:{Collection:docsName(),Id:"order-001"},ListDocuments:{Collection:docsName()},DeleteDocument:{Collection:docsName(),Id:"order-001"}})},
    network:{name:azure?"Virtual Network":"VPC Network",category:"Networks and subnets",icon:azure?"VN":"VP",limit:"Educational CIDR model, without routes or firewall. The global VPC and regional subnet in GCP are simplified to network / subnet; no packet traffic.",
      actions:()=>{
        const n=Object.values(cloudData(cloud).Networks||{})[0];
        return {CreateNetwork:{Name:"my-network",CIDR:"10.10.0.0/16"},CreateSubnet:{Name:"app",NetworkId:n?.ID||"CREATE_NETWORK_FIRST",CIDR:subnetCIDR(cloud)},List:{}};
      }},
    compute:{name:azure?"Virtual Machines":"Compute Engine",category:"Virtual compute",icon:azure?"VM":"CE",limit:"Only metadata and running/stopped transitions. No VM, image, disk, SSH or operating system is created.",
      actions:()=>{
        const n=Object.values(cloudData(cloud).Networks||{})[0];
        return {CreateVM:{Name:"web",NetworkId:n?.ID||"CREATE_NETWORK_FIRST",SubnetId:Object.keys(n?.Subnets||{})[0]||"CREATE_SUBNET_FIRST",Size:azure?"Standard_B1s":"e2-micro"},List:{},StopVM:{Id:firstCloud("VMs","CREATE_VM_FIRST",cloud)},StartVM:{Id:firstCloud("VMs","CREATE_VM_FIRST",cloud)}};
      }},
    functions:{name:azure?"Azure Functions":"Cloud Functions",category:"Built-in functions",icon:"FN",limit:"Handlers echo, uppercase and sum. Does not execute arbitrary code, deploy containers or automatically trigger pipelines.",
      actions:()=>({CreateFunction:{Name:"my-function",Handler:"echo"},List:{},Invoke:{Id:firstCloud("Functions","CREATE_FUNCTION_FIRST",cloud),Payload:(()=>{const fn=Object.values(cloudData(cloud).Functions||{})[0];return fn?.Handler==="sum"?[19,23]:fn?.Handler==="uppercase"?"hello":{message:"hello"};})()}})},
    [azure?"identity":"iam"]:{name:azure?"Identity / local RBAC":"Local IAM",category:"Educational permissions",icon:"ID",limit:"Simplified Allow/Deny rules; does not model real Azure RBAC/deny assignments or Google IAM. Only enforced through WorkloadRequest; direct API access remains unauthenticated.",
      actions:()=>({CreateRole:{Name:"object-reader",Statements:[{Effect:"Allow",Action:read,Resource:"storage/*"},{Effect:"Deny",Action:read,Resource:"storage/*/private/*"}]},List:{},Simulate:{Id:firstCloud("Roles","CREATE_ROLE_FIRST",cloud),Action:read,Resource:`storage/${storageName()}/public/config.json`}})},
    [azure?"monitor":"logging"]:{name:azure?"Azure Monitor":"Cloud Logging",category:"Logs and counters",icon:"LG",limit:"Local provider-filtered view within the latest 200 global events. No real logs, time series, CPU metrics, alerts or external dashboards.",actions:()=>({Logs:{},Metrics:{}})}
  };
  const out={};
  for(const [key,value] of Object.entries(catalog)){
    out[`${cloud}.${key}`]={...value,provider:cloud,description:value.limit.split(". ")[0]+"."};
  }
  out[`${cloud}.${azure?"aks":"gke"}`]=kubeCatalog(cloud);
  return out;
}
services.eks=kubeCatalog("aws");
Object.assign(services,cloudCatalog("azure"),cloudCatalog("gcp"));
for(const service of Object.values(services)) service.provider ||= "aws";

function node(tag, className, text) {
  const el = document.createElement(tag);
  if (className) el.className = className;
  if (text !== undefined) el.textContent = text;
  return el;
}
function notify(error) {
  $("notice").textContent = error.message || String(error);
  $("notice").hidden = false;
}
async function request(path, body) {
  const response = await fetch(path, body === undefined ? {} : {method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(body)});
  const data = await response.json();
  if (!response.ok) throw new Error(`${data.code || response.status}: ${data.message || "Server error"}`);
  return data;
}
async function refresh() {
  state = await request("/api/state");
  updateResourceCount();
  updateServiceState();
}
function updateResourceCount() {
  let count=0;
  if(provider==="aws"){
    count=["Buckets","Queues","Topics","Tables"].reduce((n,k)=>n+Object.keys(state[k]||{}).length,0);
    count+=Object.entries(state.Resources||{}).filter(([k])=>k!=="labs").reduce((n,[,v])=>n+Object.keys(v).length,0);
  } else {
    count=Object.values(cloudData()).reduce((n,resources)=>n+Object.keys(resources).length,0);
    count+=Object.values(cloudData().Networks||{}).reduce((n,network)=>n+Object.keys(network.Subnets).length,0);
  }
  for(const cluster of Object.values(state.Clusters||{}).filter(c=>c.Provider===provider)){
    count+=1+["NodeGroups","Deployments","Services","Ingresses","Policies","HPAs","Bindings"].reduce((n,key)=>n+Object.keys(cluster[key]||{}).length,0)+cluster.Nodes.length+cluster.Pods.length;
  }
  $("resource-count").textContent=count;
}
function updateServiceState() {
  if(!services[selected] || services[selected].provider!==provider) return;
  if(selected==="eks" || selected.endsWith(".aks") || selected.endsWith(".gke")){
    $("service-state").textContent=pretty(Object.fromEntries(Object.entries(state.Clusters||{}).filter(([,c])=>c.Provider===provider)));
    return;
  }
  if(provider!=="aws"){
    const category=selected.split(".")[1];
    const fields={storage:"Storage",cosmos:"Collections",firestore:"Collections",network:"Networks",compute:"VMs",functions:"Functions",identity:"Roles",iam:"Roles"};
    let data=cloudData()[fields[category]];
    if(category==="servicebus"||category==="pubsub") data={Queues:cloudData().Queues,Topics:cloudData().Topics,Subscriptions:cloudData().Subscriptions};
    if(category==="monitor"||category==="logging") data={Events:(state.Events||[]).filter(event=>event.service.startsWith(provider+"."))};
    $("service-state").textContent=pretty(data||{});
    return;
  }
  const field = {s3:"Buckets",sqs:"Queues",sns:"Topics",dynamodb:"Tables"}[selected];
  const data = field ? state[field] : selected === "cloudwatch" ? {Events:(state.Events||[]).filter(event=>!event.service.startsWith("azure.")&&!event.service.startsWith("gcp.")),Metrics:state.Resources?.cloudwatch || {}} : state.Resources?.[selected];
  $("service-state").textContent = pretty(data || {});
}
function loadExample() {
  const params = services[selected].actions()[$("operation").value];
  $("params").value = pretty(params);
}
function showService(name, action, params) {
  selected = name;
  const service = services[name];
  $("service-title").textContent = service.name;
  $("service-eyebrow").textContent = `${service.category.toUpperCase()} / ${["s3","sqs","sns","dynamodb"].includes(name)?"PARTIAL CLI COMPATIBILITY":"EDUCATIONAL SIMULATION"}`;
  $("service-description").textContent = service.description;
  $("service-limit").textContent = service.limit;
  $("operation").replaceChildren(...Object.keys(service.actions()).map(a=>{const el=node("option","",a);el.value=a;return el;}));
  if (action) $("operation").value = action;
  loadExample();
  if (params) $("params").value = pretty(params);
  updateServiceState();
}
function route() {
  const parts=location.hash.slice(1).split("/");
  const explicit=Object.hasOwn(providers,parts[0]);
  provider=explicit?parts[0]:"aws";
  const name=(explicit?parts[1]:parts[0])||"home";
  const key=provider==="aws"?name:`${provider}.${name}`;
  const isService=services[key]?.provider===provider;
  const page = isService ? "service" : ["home","labs","guide"].includes(name) ? name : "home";
  if(renderedProvider!==provider) renderProvider();
  for (const p of document.querySelectorAll(".page")) p.hidden = p.id !== page;
  document.querySelectorAll(".sidebar nav a").forEach(a=>a.classList.toggle("active",a.getAttribute("href")===hrefFor(name)));
  document.querySelectorAll(".provider-tabs a").forEach(a=>a.classList.toggle("active",a.dataset.cloud===provider));
  $("breadcrumb").textContent=providers[provider].name+" / "+(isService?services[key].name:{home:"Overview",labs:"Labs",guide:"Guide and local API"}[page]);
  if (isService) showService(key);
}
function renderLabCards() {
  const track=$("lab-track").value;
  const list=providerLabs().filter(lab=>track==="all"||(lab.track||"foundations")===track);
  $("lab-list").replaceChildren(...list.map(labCard));
}
function renderProvider() {
  renderedProvider=provider;currentLab=null;$("lab-detail").hidden=true;
  $("notice").hidden=true;
  $("response").textContent="Run an operation to see its result.";
  $("response-status").textContent="READY";$("response-status").className="badge";
  document.body.dataset.provider=provider;
  const info=providers[provider],list=providerLabs(),entries=Object.entries(services).filter(([,s])=>s.provider===provider);
  document.querySelectorAll("[data-page]").forEach(a=>a.href=hrefFor(a.dataset.page));
  $("explore-services").href=hrefFor(info.first);
  $("guide-nav-label").textContent=provider==="aws"?"AWS CLI and limitations":"Guide and local API";
  $("cloud-scope").textContent=info.name+" / independent sandbox";
  $("cloud-eyebrow").textContent=info.name.toUpperCase()+" / LEARN BY BUILDING";
  $("hero-description").textContent=info.description;
  $("cloud-disclaimer").textContent=info.disclaimer+" Do not use real credentials or data.";
  $("art-network").textContent=info.network;$("art-compute").textContent=info.compute;$("art-storage").textContent=info.storage;
  $("art-region").textContent=provider==="aws"?"us-east-1":"sandbox / local";
  $("service-count").textContent=entries.length;
  $("nav-lab-count").textContent=String(list.length).padStart(2,"0");
  $("lab-count").textContent=String(list.length).padStart(2,"0");
  $("home-labs").replaceChildren(...list.slice(0,3).map(labCard));
  $("lab-track").value="all";renderLabCards();
  $("service-nav").replaceChildren();$("service-cards").replaceChildren();
  for(const [key,service] of entries){
    const link=node("a","",service.name);link.href=hrefFor(key);link.append(node("span","",service.icon));$("service-nav").append(link);
    const card=node("a","service-card");card.href=hrefFor(key);
    const text=node("div");text.append(node("b","",service.name),node("small","",service.category));
    card.append(node("div","service-icon",service.icon),text);$("service-cards").append(card);
  }
  $("aws-guide-content").hidden=provider!=="aws";$("cloud-guide-content").hidden=provider==="aws";
  $("guide-title").textContent=provider==="aws"?"AWS CLI, local endpoint.":info.name+": Educational API.";
  $("guide-intro").textContent=provider==="aws"?"A subset of AWS CLI v2 for S3, SQS, SNS and DynamoDB. EKS uses the educational API, not kubectl. Always use an explicit endpoint and dummy credentials.":"HTTP examples against your machine. No accounts are connected, no credentials are used and real provider CLIs are not supported.";
  const create=provider==="azure"?"CreateContainer":"CreateBucket",field=provider==="azure"?"Container":"Bucket";
  $("cloud-api-example").textContent=`curl -sS ${location.origin}/api/execute \\\n  -H 'Content-Type: application/json' \\\n  -d '${JSON.stringify({service:provider+".storage",action:create,params:{[field]:"my-storage"}})}'\n\n# Start a Kubernetes lab guide without creating a real cluster:\ncurl -sS ${location.origin}/api/labs/start \\\n  -H 'Content-Type: application/json' \\\n  -d '${JSON.stringify({ID:(provider==="azure"?"aks":"gke")+"-basics"})}'`;
  updateResourceCount();
}
async function execute(service, action, params, output, badge) {
  const sourceProvider=services[service].provider;
  const visible=()=>provider===sourceProvider&&(output!==$("response")||selected===service);
  $("notice").hidden = true;
  if (badge) { badge.textContent="RUNNING"; badge.className="badge"; }
  try {
    const data = await request("/api/execute",{service,action,params});
    if(visible()) {
      output.textContent = pretty(data);
      if (badge) { badge.textContent="OK";badge.className="badge ok"; }
    }
    await refresh();
    return data;
  } catch (error) {
    if(visible()){
      output.textContent = error.message;
      if (badge) {badge.textContent="ERROR";badge.className="badge error";}
    }
    notify(new Error(providers[sourceProvider].name+" / "+error.message));
  }
}
function labCard(lab) {
  const a = node("a","card");
  a.href = hrefFor("labs",lab.provider||"aws");
  a.append(node("span","level",lab.level),node("h3","",lab.title),node("p","",lab.summary),node("div","mini-flow",lab.flow.join(" / ")));
  const link = node("div","card-link","Open lab");
  link.append(node("span","","→"));a.append(link);
  a.addEventListener("click",()=>selectLab(lab));
  return a;
}
function examplePanel(examples) {
  const details=node("details","code-examples");
  details.append(node("summary","","View CLI command / API call"));
  const toolbar=node("div","example-toolbar"),label=node("label","","Format"),select=node("select"),copy=node("button","button secondary","Copy");
  label.append(select);
  const note=node("p","example-note"),code=node("pre");code.tabIndex=0;
  for(const [index,example] of examples.entries()){
    const option=node("option","",example.title);option.value=index;select.append(option);
  }
  const render=()=>{
    const example=examples[Number(select.value)];
    code.textContent=example.code;
    note.textContent=example.kind==="aws-cli"?"Real AWS CLI against the simulator. Set up the terminal variables shown above; never omit --endpoint-url.":example.kind==="boto3"?"Real boto3 SDK against the local endpoint with dummy credentials. Requires Python 3 and a recent boto3.":"Calls /api/execute, our educational API. NOT a native AWS, Azure or Google Cloud API call. Python uses only its standard library.";
    copy.textContent="Copy";
  };
  select.addEventListener("change",render);
  copy.addEventListener("click",async()=>{
    try {await navigator.clipboard.writeText(code.textContent);copy.textContent="Copied";}
    catch(error){notify(new Error("Could not copy. Select the block and copy it manually: "+error.message));}
  });
  toolbar.append(label,copy);details.append(toolbar,note,code);render();
  return details;
}
function selectLab(lab) {
  currentLab = lab.id;
  const detail = $("lab-detail");
  detail.hidden = false; detail.replaceChildren();
  const panel = node("div","panel");
  const heading = node("div","lab-header");
  const title = node("div");
  title.append(node("div","eyebrow",lab.level),node("h2","",lab.title));
  const deploy = node("button","button primary","Start / resume lab →");
  heading.append(title,deploy); panel.append(heading,node("p","",lab.summary));
  const flow = node("div","flow");
  lab.flow.forEach((value,i)=>{if(i) flow.append(node("span","flow-arrow","→"));flow.append(node("div","flow-node",value));});
  panel.append(flow);
  const columns = node("div","lab-columns"), learn = node("div"), template = node("div");
  learn.append(node("h3","","What you will learn"));
  const list = node("ol","learn-list");
  lab.learn.forEach(item=>list.append(node("li","",item)));
  learn.append(list);
  template.append(node("h3","","Infrastructure blueprint"),node("pre","",lab.template));
  columns.append(learn,template);panel.append(columns,node("div","disclaimer",lab.reality));
  const terminal=node("div","terminal-help");
  terminal.append(node("h3","","Your terminal, step by step"),node("p","","Starting only prepares the guide: it does not create infrastructure. Run the displayed command in your terminal, then click Check step. Verification does not run the command for you. Each step uses IDs returned by previous steps; all endpoints are local."));
  if((lab.provider||"aws")==="aws"){
    const setup=node("details","code-examples");setup.append(node("summary","","Set up AWS CLI (once in a dedicated terminal)"));
    setup.append(node("p","example-note","Requires AWS CLI v2. Use dummy credentials only; no aws configure needed. Each Python/boto3 example already includes the endpoint and credentials."));
    const code=node("pre","",$("cli-setup").textContent);code.tabIndex=0;setup.append(code);terminal.append(setup);
  }
  const steps = node("div","steps"), checks = node("div"), result = node("pre","","Start the lab to see the first command. Resources are created only when you run it.");
  result.tabIndex=0;
  const checkButton = node("button","button primary","Check step");
  checkButton.disabled = true;
  panel.append(terminal,steps,checkButton,checks,node("h3","","Last step result"),result);detail.append(panel);
  const renderProgress=data=>{
    steps.replaceChildren();checks.replaceChildren();
    steps.append(node("div","eyebrow",`${data.completed} / ${data.total} STEPS VERIFIED`));
    if(data.step){
      const step=data.step;
      steps.append(node("h3","",`${data.completed+1}. ${step.title}`),node("p","",data.phase));
      if(step.expected) steps.append(node("p","step-expected","Expected result: "+JSON.stringify(step.expected)));
      const code=examplePanel(step.examples);code.open=true;steps.append(code);
    } else {
      steps.append(node("h3","",data.passed?"Lab complete: steps and final state verified.":"All steps verified; review the final checks."));
    }
    if(data.completed_titles.length){
      const history=node("details","code-examples");history.append(node("summary","",`Completed steps (${data.completed})`));
      const list=node("ol","learn-list");data.completed_titles.forEach(title=>list.append(node("li","",title)));history.append(list);steps.append(history);
    }
    if(data.verification){
      const verification=data.verification;
      checks.append(node("div","check "+(verification.passed?"pass":"fail"),verification.passed?"OK / Step verified":verification.message));
    }
    if(data.checks) checks.append(...data.checks.map(c=>node("div",`check ${c.passed?"pass":"fail"}`,`${c.passed?"OK":"PENDING"} / ${c.title}`)));
    if(data.last_result!==undefined)result.textContent=pretty(data.last_result);
    checkButton.textContent=data.finished?"Review final result":"Check step";
    checkButton.disabled=false;
  };
  deploy.addEventListener("click",async()=>{
    deploy.disabled=true; $("notice").hidden=true;
    try {
      const data = await request("/api/labs/start",{ID:lab.id});
      if (currentLab !== lab.id) return;
      renderProgress(data);await refresh();
    } catch(error) {notify(error);} finally {deploy.disabled=false;}
  });
  checkButton.addEventListener("click",async()=>{
    checkButton.disabled=true;
    try {
      const data = await request("/api/labs/verify",{ID:lab.id});
      if(currentLab!==lab.id)return;
      renderProgress(data);
      await refresh();
    } catch(error){notify(error);}finally{checkButton.disabled=false;}
  });
  setTimeout(()=>detail.scrollIntoView({behavior:"smooth",block:"start"}),0);
}
window.addEventListener("hashchange",route);
$("operation").addEventListener("change",loadExample);
$("reset-example").addEventListener("click",loadExample);
$("refresh-state").addEventListener("click",()=>refresh().catch(notify));
$("lab-track").addEventListener("change",renderLabCards);
$("execute").addEventListener("click",async()=>{
  let params;
  try {params=JSON.parse($("params").value);if(!params || Array.isArray(params) || typeof params!=="object") throw new Error("Parameters must be a JSON object");}
  catch(error){notify(error);return;}
  $("execute").disabled=true;
  try {await execute(selected,$("operation").value,params,$("response"),$("response-status"));}
  finally {$("execute").disabled=false;}
});
async function init() {
  $("endpoint").textContent = location.host;
  $("cli-setup").textContent = `# Dedicated terminal. Does not use your real credentials.\nexport AWS_ACCESS_KEY_ID=test\nexport AWS_SECRET_ACCESS_KEY=test\nunset AWS_SESSION_TOKEN AWS_PROFILE AWS_DEFAULT_PROFILE\nexport AWS_DEFAULT_REGION=us-east-1\nexport AWS_EC2_METADATA_DISABLED=true\nexport AWS_REQUEST_CHECKSUM_CALCULATION=when_required\nexport AWS_RESPONSE_CHECKSUM_VALIDATION=when_required\nexport AWS_PAGER=""\n\n# Every command includes --endpoint-url; do not omit it.\naws --endpoint-url ${location.origin} s3api list-buckets`;
  $("cli-example").textContent = `aws --endpoint-url ${location.origin} sqs create-queue --queue-name demo\n\naws --endpoint-url ${location.origin} sqs send-message \\\n  --queue-url ${qurl("demo")} --message-body 'Hello local AWS'\n\naws --endpoint-url ${location.origin} sqs receive-message \\\n  --queue-url ${qurl("demo")} --visibility-timeout 30\n\n# Acknowledge with delete-message and the returned ReceiptHandle.`;
  try {
    const [health,,list] = await Promise.all([request("/healthz"),refresh(),request("/api/labs")]);
    if(health.status!=="ok") throw new Error("Server unavailable");
    catalog=list;
    route();
  } catch(error) {$("health-dot").classList.add("offline");notify(error);}
}
init();
