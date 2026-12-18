package session

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
)

func TestBuildExecuteCommandInput_Login(t *testing.T) {
	input := buildExecuteCommandInput(ExecOptions{Cluster: "prod", TaskARN: "arn:task", Container: "app"})

	if aws.ToString(input.Cluster) != "prod" || aws.ToString(input.Task) != "arn:task" || aws.ToString(input.Container) != "app" {
		t.Fatalf("unexpected target: %+v", input)
	}
	if !input.Interactive {
		t.Fatal("expected Interactive to be true")
	}
	if got := aws.ToString(input.Command); got != ecsLoginCommand {
		t.Fatalf("got Command %q, want %q", got, ecsLoginCommand)
	}
}

func TestBuildExecuteCommandInput_Command(t *testing.T) {
	input := buildExecuteCommandInput(ExecOptions{Command: "echo 'hi' | tr a-z A-Z"})

	want := `/bin/sh -c 'echo '\''hi'\'' | tr a-z A-Z'`
	if got := aws.ToString(input.Command); got != want {
		t.Fatalf("got Command %q, want %q", got, want)
	}
}
