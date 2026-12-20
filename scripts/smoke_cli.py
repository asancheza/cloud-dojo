#!/usr/bin/env python3
"""Exercise real AWS CLI protocols against a loopback-only simulator."""
import argparse
import ipaddress
import json
import os
from pathlib import Path
import subprocess
import tempfile
import urllib.parse
import uuid


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--endpoint", default="http://127.0.0.1:4566")
    args = parser.parse_args()
    endpoint = urllib.parse.urlparse(args.endpoint)
    if endpoint.scheme != "http" or endpoint.username or endpoint.query or endpoint.fragment or endpoint.path not in ("", "/"):
        parser.error("Use an http loopback endpoint with no credentials, path or query")
    try:
        local = endpoint.hostname == "localhost" or ipaddress.ip_address(endpoint.hostname).is_loopback
    except ValueError:
        local = False
    if not local:
        parser.error("Only loopback endpoints are allowed")
    suffix = "smoke-" + uuid.uuid4().hex[:12]
    with tempfile.TemporaryDirectory(prefix="awslab-cli-") as directory:
        directory = Path(directory)
        config = directory / "config"
        config.write_text("")
        env = {k: v for k, v in os.environ.items() if not k.startswith("AWS_")}
        env.update(
            AWS_ACCESS_KEY_ID="test", AWS_SECRET_ACCESS_KEY="test",
            AWS_DEFAULT_REGION="us-east-1", AWS_EC2_METADATA_DISABLED="true",
            AWS_CONFIG_FILE=str(config), AWS_SHARED_CREDENTIALS_FILE=str(config),
            AWS_PAGER="", AWS_MAX_ATTEMPTS="1",
            AWS_REQUEST_CHECKSUM_CALCULATION="when_required",
            AWS_RESPONSE_CHECKSUM_VALIDATION="when_required",
        )

        def aws(*command):
            result = subprocess.run(
                ["aws", "--endpoint-url", args.endpoint, "--output", "json", *command],
                env=env, text=True, capture_output=True, timeout=30, check=False,
            )
            if result.returncode:
                raise RuntimeError(f"aws {' '.join(command)}\n{result.stderr}")
            return json.loads(result.stdout) if result.stdout.strip() else {}

        cleanup = []
        try:
            aws("s3api", "create-bucket", "--bucket", suffix)
            cleanup.append(("s3api", "delete-bucket", "--bucket", suffix))
            source, target = directory / "source.bin", directory / "download.bin"
            source.write_bytes(b"\x00\xffAWS local\n")
            aws("s3api", "put-object", "--bucket", suffix, "--key", "dir/hello world.bin", "--body", str(source))
            cleanup.append(("s3api", "delete-object", "--bucket", suffix, "--key", "dir/hello world.bin"))
            aws("s3api", "get-object", "--bucket", suffix, "--key", "dir/hello world.bin", str(target))
            assert source.read_bytes() == target.read_bytes(), "S3 binary integrity"
            objects = aws("s3api", "list-objects-v2", "--bucket", suffix, "--prefix", "dir/")
            assert objects["Contents"][0]["Key"] == "dir/hello world.bin", objects
            assert any(b["Name"] == suffix for b in aws("s3api", "list-buckets")["Buckets"])
            print("OK S3: bucket, binary put/get, encoded key, list")

            queue = aws("sqs", "create-queue", "--queue-name", suffix)["QueueUrl"]
            cleanup.append(("sqs", "delete-queue", "--queue-url", queue))
            aws("sqs", "send-message", "--queue-url", queue, "--message-body", "hello")
            message = aws("sqs", "receive-message", "--queue-url", queue)["Messages"][0]
            assert message["Body"] == "hello", message
            assert not aws("sqs", "receive-message", "--queue-url", queue).get("Messages")
            aws("sqs", "delete-message", "--queue-url", queue, "--receipt-handle", message["ReceiptHandle"])
            attrs = aws("sqs", "get-queue-attributes", "--queue-url", queue, "--attribute-names", "All")["Attributes"]
            assert attrs["ApproximateNumberOfMessages"] == "0", attrs
            print("OK SQS: send, visibility, receipt, delete, attributes")

            topic = aws("sns", "create-topic", "--name", suffix)["TopicArn"]
            cleanup.append(("sns", "delete-topic", "--topic-arn", topic))
            aws("sns", "subscribe", "--topic-arn", topic, "--protocol", "sqs", "--notification-endpoint", attrs["QueueArn"])
            assert aws("sns", "list-subscriptions-by-topic", "--topic-arn", topic)["Subscriptions"]
            assert any(t["TopicArn"] == topic for t in aws("sns", "list-topics")["Topics"])
            aws("sns", "publish", "--topic-arn", topic, "--message", "fanout")
            message = aws("sqs", "receive-message", "--queue-url", queue)["Messages"][0]
            assert json.loads(message["Body"])["Message"] == "fanout", message
            print("OK SNS: topic, subscriptions, publish -> SQS")

            aws("dynamodb", "create-table", "--table-name", suffix, "--billing-mode", "PAY_PER_REQUEST",
                "--attribute-definitions", "AttributeName=id,AttributeType=S",
                "--key-schema", "AttributeName=id,KeyType=HASH")
            cleanup.append(("dynamodb", "delete-table", "--table-name", suffix))
            item = {"id": {"S": "1"}, "total": {"N": "42"}}
            aws("dynamodb", "put-item", "--table-name", suffix, "--item", json.dumps(item))
            found = aws("dynamodb", "get-item", "--table-name", suffix, "--key", '{"id":{"S":"1"}}')
            assert found["Item"] == item, found
            assert aws("dynamodb", "scan", "--table-name", suffix)["Count"] == 1
            aws("dynamodb", "delete-item", "--table-name", suffix, "--key", '{"id":{"S":"1"}}')
            assert "Item" not in aws("dynamodb", "get-item", "--table-name", suffix, "--key", '{"id":{"S":"1"}}')
            print("OK DynamoDB: table, put/get/scan/delete")
        finally:
            failures = []
            for command in reversed(cleanup):
                try:
                    aws(*command)
                except (RuntimeError, subprocess.TimeoutExpired) as error:
                    failures.append(str(error))
            if failures:
                raise RuntimeError("Cleanup failed:\n" + "\n".join(failures))


if __name__ == "__main__":
    main()
