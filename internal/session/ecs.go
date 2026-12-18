package session

import (
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
)

// ECS Exec runs the command without a shell, so the login shell falls back to
// /bin/sh inside a /bin/sh wrapper when /bin/bash is missing.
const ecsLoginCommand = `/bin/sh -c '[ -x /bin/bash ] && exec /bin/bash || exec /bin/sh'`

type ECSAPI interface {
	ExecuteCommand(ctx context.Context, params *ecs.ExecuteCommandInput, optFns ...func(*ecs.Options)) (*ecs.ExecuteCommandOutput, error)
}

type ExecOptions struct {
	Cluster   string
	TaskARN   string
	Container string
	SSMTarget string
	Command   string
	Profile   string
	Region    string
	Endpoint  string
}

// Exec opens an ECS Exec session to a container, the same way as
// `aws ecs execute-command`.
func Exec(ctx context.Context, client ECSAPI, opts ExecOptions) error {
	output, err := client.ExecuteCommand(ctx, buildExecuteCommandInput(opts))
	if err != nil {
		return fmt.Errorf("execute command on %s (%s): %w", opts.TaskARN, opts.Container, err)
	}
	if output.Session == nil {
		return fmt.Errorf("execute command on %s (%s): no session returned", opts.TaskARN, opts.Container)
	}

	args, err := buildPluginArgs(
		pluginSession{
			SessionId:  aws.ToString(output.Session.SessionId),
			TokenValue: aws.ToString(output.Session.TokenValue),
			StreamUrl:  aws.ToString(output.Session.StreamUrl),
		},
		pluginParams{Target: opts.SSMTarget},
		opts.Region, opts.Profile, opts.Endpoint,
	)
	if err != nil {
		return err
	}
	return runPlugin(ctx, args)
}

func buildExecuteCommandInput(opts ExecOptions) *ecs.ExecuteCommandInput {
	command := ecsLoginCommand
	if opts.Command != "" {
		command = "/bin/sh -c " + shellQuote(opts.Command)
	}
	return &ecs.ExecuteCommandInput{
		Cluster:     aws.String(opts.Cluster),
		Task:        aws.String(opts.TaskARN),
		Container:   aws.String(opts.Container),
		Command:     aws.String(command),
		Interactive: true,
	}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
