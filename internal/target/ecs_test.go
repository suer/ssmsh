package target

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/aws/smithy-go"
)

const webServiceARN = "arn:aws:ecs:ap-northeast-1:123456789012:service/prod/web"

func execContainer(name, runtimeID string) ecstypes.Container {
	return ecstypes.Container{
		Name:      aws.String(name),
		RuntimeId: aws.String(runtimeID),
		ManagedAgents: []ecstypes.ManagedAgent{
			{Name: ecstypes.ManagedAgentNameExecuteCommandAgent, LastStatus: aws.String("RUNNING")},
		},
	}
}

func execTask(id string, createdAt time.Time, containers ...ecstypes.Container) ecstypes.Task {
	return ecstypes.Task{
		TaskArn:              aws.String("arn:aws:ecs:ap-northeast-1:123456789012:task/prod/" + id),
		LastStatus:           aws.String("RUNNING"),
		EnableExecuteCommand: true,
		CreatedAt:            aws.Time(createdAt),
		Containers:           containers,
	}
}

func TestParseServiceARN(t *testing.T) {
	cases := map[string]ecsService{
		webServiceARN: {Cluster: "prod", Name: "web"},
		"arn:aws:ecs:ap-northeast-1:123456789012:service/web": {Cluster: "default", Name: "web"},
	}
	for arn, want := range cases {
		got, ok := parseServiceARN(arn)
		if !ok || got != want {
			t.Fatalf("parseServiceARN(%q) = %+v, %v; want %+v", arn, got, ok, want)
		}
	}
	if _, ok := parseServiceARN("arn:aws:ecs:ap-northeast-1:123456789012:cluster/prod"); ok {
		t.Fatal("expected cluster ARN to be rejected")
	}
}

func TestTaskCandidates_Filters(t *testing.T) {
	now := time.Now()
	svc := ecsService{Cluster: "prod", Name: "web"}

	noAgent := execContainer("sidecar", "rt-side")
	noAgent.ManagedAgents = nil
	got := taskCandidates(execTask("t1", now, execContainer("app", "rt-app"), noAgent), svc, "web")
	if len(got) != 1 || got[0].ECS.Container != "app" {
		t.Fatalf("got %+v, want only the app container", got)
	}
	want := ECSContainer{
		Cluster: "prod", Service: "web",
		TaskARN: "arn:aws:ecs:ap-northeast-1:123456789012:task/prod/t1", TaskID: "t1",
		Container: "app", RuntimeID: "rt-app",
	}
	if got[0].ECS != want || got[0].Kind != KindECS || !got[0].LaunchTime.Equal(now) {
		t.Fatalf("got %+v, want ECS %+v", got[0], want)
	}
	if got[0].ECS.SSMTarget() != "ecs:prod_t1_rt-app" {
		t.Fatalf("got SSM target %q", got[0].ECS.SSMTarget())
	}

	disabled := execTask("t2", now, execContainer("app", "rt"))
	disabled.EnableExecuteCommand = false
	if got := taskCandidates(disabled, svc, "web"); len(got) != 0 {
		t.Fatalf("exec disabled task: got %+v, want none", got)
	}

	stopping := execTask("t3", now, execContainer("app", "rt"))
	stopping.LastStatus = aws.String("DEACTIVATING")
	if got := taskCandidates(stopping, svc, "web"); len(got) != 0 {
		t.Fatalf("stopping task: got %+v, want none", got)
	}
}

func TestResolve_ECSSingleMatch(t *testing.T) {
	clients := Clients{
		EC2:     &fakeEC2{output: &ec2.DescribeInstancesOutput{}},
		Tagging: &fakeTagging{arns: []string{webServiceARN}},
		ECS:     &fakeECS{tasks: []ecstypes.Task{execTask("t1", time.Now(), execContainer("app", "rt"))}},
	}
	got, err := Resolve(context.Background(), clients, "web", failSelector(t))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Kind != KindECS || got.ECS.TaskID != "t1" || got.ECS.Container != "app" {
		t.Fatalf("got %+v, want ECS task t1 container app", got)
	}
}

func TestResolve_MixedEC2AndECS_SortedByLaunchTimeDesc(t *testing.T) {
	t1 := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	clients := Clients{
		EC2: &fakeEC2{output: &ec2.DescribeInstancesOutput{Reservations: []types.Reservation{
			{Instances: []types.Instance{{InstanceId: aws.String("i-mid"), LaunchTime: &t2}}},
		}}},
		Tagging: &fakeTagging{arns: []string{webServiceARN}},
		ECS: &fakeECS{tasks: []ecstypes.Task{
			execTask("old", t1, execContainer("app", "rt1")),
			execTask("new", t3, execContainer("app", "rt3"), execContainer("worker", "rt4")),
		}},
	}
	var got []string
	selector := func(_ string, candidates []Candidate) (Candidate, error) {
		for _, c := range candidates {
			got = append(got, c.Label())
		}
		return candidates[0], nil
	}
	if _, err := Resolve(context.Background(), clients, "web", selector); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{
		"ecs prod/web task new container app",
		"ecs prod/web task new container worker",
		"i-mid",
		"ecs prod/web task old container app",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestResolve_ECSAccessDeniedIgnoredWhenEC2Found(t *testing.T) {
	clients := Clients{
		EC2: &fakeEC2{output: &ec2.DescribeInstancesOutput{Reservations: []types.Reservation{
			{Instances: []types.Instance{{InstanceId: aws.String("i-aaa")}}},
		}}},
		Tagging: &fakeTagging{err: &smithy.GenericAPIError{Code: "AccessDeniedException"}},
		ECS:     &fakeECS{},
	}
	got, err := Resolve(context.Background(), clients, "web", failSelector(t))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.InstanceID != "i-aaa" {
		t.Fatalf("got %q, want i-aaa", got.InstanceID)
	}
}

func TestResolve_AccessDeniedReportedWhenNothingFound(t *testing.T) {
	clients := Clients{
		EC2:     &fakeEC2{output: &ec2.DescribeInstancesOutput{}},
		Tagging: &fakeTagging{err: &smithy.GenericAPIError{Code: "AccessDeniedException"}},
		ECS:     &fakeECS{},
	}
	_, err := Resolve(context.Background(), clients, "web", failSelector(t))
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("got %v, want the access denied error", err)
	}
}

func TestResolve_ECSOtherErrorReturned(t *testing.T) {
	clients := Clients{
		EC2: &fakeEC2{output: &ec2.DescribeInstancesOutput{Reservations: []types.Reservation{
			{Instances: []types.Instance{{InstanceId: aws.String("i-aaa")}}},
		}}},
		Tagging: &fakeTagging{err: errors.New("boom")},
		ECS:     &fakeECS{},
	}
	if _, err := Resolve(context.Background(), clients, "web", failSelector(t)); err == nil {
		t.Fatal("expected error")
	}
}
