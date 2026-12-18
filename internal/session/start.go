package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
)

const (
	nonInteractiveCommandDocument = "AWS-StartNonInteractiveCommand"
	portForwardingDocument        = "AWS-StartPortForwardingSession"
)

type StartOptions struct {
	Target     string
	Command    string
	LocalPort  int
	RemotePort int
	Profile    string
	Region     string
	Endpoint   string
}

// Start opens a Session Manager session to an EC2 instance, or to an ECS
// container when Target is an "ecs:" target.
func Start(ctx context.Context, client SSMAPI, opts StartOptions) error {
	input := buildStartSessionInput(opts.Target, opts.Command, opts.LocalPort, opts.RemotePort)

	output, err := client.StartSession(ctx, input)
	if err != nil {
		return fmt.Errorf("start session for %s: %w", opts.Target, err)
	}

	args, err := buildPluginArgs(
		pluginSession{
			SessionId:  aws.ToString(output.SessionId),
			TokenValue: aws.ToString(output.TokenValue),
			StreamUrl:  aws.ToString(output.StreamUrl),
		},
		pluginParams{
			Target:       aws.ToString(input.Target),
			DocumentName: aws.ToString(input.DocumentName),
			Parameters:   input.Parameters,
		},
		opts.Region, opts.Profile, opts.Endpoint,
	)
	if err != nil {
		return err
	}
	return runPlugin(ctx, args)
}

func runPlugin(ctx context.Context, args []string) error {
	cmd := exec.CommandContext(ctx, pluginBinary, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	signal.Ignore(syscall.SIGINT)
	defer signal.Reset(syscall.SIGINT)

	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		return fmt.Errorf("run %s: %w", pluginBinary, err)
	}
	return nil
}

func buildStartSessionInput(instanceID, command string, localPort, remotePort int) *ssm.StartSessionInput {
	input := &ssm.StartSessionInput{Target: aws.String(instanceID)}
	switch {
	case command != "":
		input.DocumentName = aws.String(nonInteractiveCommandDocument)
		input.Parameters = map[string][]string{"command": {command}}
	case localPort != 0:
		input.DocumentName = aws.String(portForwardingDocument)
		input.Parameters = map[string][]string{
			"portNumber":      {strconv.Itoa(remotePort)},
			"localPortNumber": {strconv.Itoa(localPort)},
		}
	}
	return input
}

type pluginSession struct {
	SessionId  string `json:"SessionId"`
	TokenValue string `json:"TokenValue"`
	StreamUrl  string `json:"StreamUrl"`
}

type pluginParams struct {
	Target       string              `json:"Target"`
	DocumentName string              `json:"DocumentName,omitempty"`
	Parameters   map[string][]string `json:"Parameters,omitempty"`
}

func buildPluginArgs(sess pluginSession, params pluginParams, region, profile, endpoint string) ([]string, error) {
	respJSON, err := json.Marshal(sess)
	if err != nil {
		return nil, fmt.Errorf("marshal start session response: %w", err)
	}
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("marshal start session params: %w", err)
	}

	return []string{
		string(respJSON),
		region,
		"StartSession",
		profile,
		string(paramsJSON),
		endpoint,
	}, nil
}
