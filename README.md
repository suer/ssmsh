# ssmsh

A CLI to log in to EC2 instances and ECS containers via AWS Systems Manager Session Manager.

Instead of `aws ssm start-session --target <instance-id>` or `aws ecs execute-command ...`, it lets you log in intuitively using an EC2 Name tag or an ECS service Hostname tag.

## Install

Download a prebuilt binary from the [Releases page](https://github.com/suer/ssmsh/releases).

Or install via [mise](https://mise.jdx.dev/):

```sh
mise use -g github:suer/ssmsh
```

## Prerequisites

- [session-manager-plugin](https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-working-with-install-plugin.html) installed and available on PATH
- AWS credentials available (`AWS_PROFILE` / `AWS_REGION`, `~/.aws/config`, etc.)

## Required IAM Policy

- `AmazonSSMManagedInstanceCore`

For ECS tasks:

- Caller: `tag:GetResources`, `ecs:ListTasks`, `ecs:DescribeTasks`, `ecs:ExecuteCommand` (and `ssm:StartSession` for `-L`)
- Task role: the permissions required by [ECS Exec](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/ecs-exec.html), and the service needs `enableExecuteCommand`

## Build

```sh
go build -o ssmsh .
```

## Usage

```sh
# By instance ID
ssmsh i-0123456789abcdef0

# By EC2 Name tag or ECS service Hostname tag
ssmsh web-server-01

# Run a command and exit (like ssh -c)
ssmsh web-server-01 -c "uname -a"

# Forward a local port to a remote port on the instance (like ssh -L)
ssmsh web-server-01 -L 10080:80

# Explicit profile/region
ssmsh web-server-01 --profile myprofile --region ap-northeast-1

# Print version
ssmsh -v
```

The name is looked up among running EC2 instances by Name tag and among running ECS Exec enabled containers whose service has a matching Hostname tag. If multiple targets match, you can interactively pick one from the candidates, newest first.

On ECS containers, the login shell is `/bin/bash`, falling back to `/bin/sh` when bash is not available.

## Test

```sh
mise run test
```
