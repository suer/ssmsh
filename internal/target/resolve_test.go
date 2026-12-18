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
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	tagging "github.com/aws/aws-sdk-go-v2/service/resourcegroupstaggingapi"
	taggingtypes "github.com/aws/aws-sdk-go-v2/service/resourcegroupstaggingapi/types"
)

type fakeEC2 struct {
	output *ec2.DescribeInstancesOutput
	err    error
}

func (f *fakeEC2) DescribeInstances(ctx context.Context, params *ec2.DescribeInstancesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	return f.output, f.err
}

type fakeTagging struct {
	arns []string
	err  error
}

func (f *fakeTagging) GetResources(ctx context.Context, params *tagging.GetResourcesInput, optFns ...func(*tagging.Options)) (*tagging.GetResourcesOutput, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := &tagging.GetResourcesOutput{}
	for _, arn := range f.arns {
		out.ResourceTagMappingList = append(out.ResourceTagMappingList, taggingtypes.ResourceTagMapping{ResourceARN: aws.String(arn)})
	}
	return out, nil
}

type fakeECS struct {
	tasks []ecstypes.Task
}

func (f *fakeECS) ListTasks(ctx context.Context, params *ecs.ListTasksInput, optFns ...func(*ecs.Options)) (*ecs.ListTasksOutput, error) {
	out := &ecs.ListTasksOutput{}
	for _, t := range f.tasks {
		out.TaskArns = append(out.TaskArns, aws.ToString(t.TaskArn))
	}
	return out, nil
}

func (f *fakeECS) DescribeTasks(ctx context.Context, params *ecs.DescribeTasksInput, optFns ...func(*ecs.Options)) (*ecs.DescribeTasksOutput, error) {
	return &ecs.DescribeTasksOutput{Tasks: f.tasks}, nil
}

func ec2Only(client EC2API) Clients {
	return Clients{EC2: client, ECS: &fakeECS{}, Tagging: &fakeTagging{}}
}

func failSelector(t *testing.T) Selector {
	return func(name string, candidates []Candidate) (Candidate, error) {
		t.Fatal("selector should not be called")
		return Candidate{}, nil
	}
}

func TestResolve_InstanceIDPrefix(t *testing.T) {
	client := &fakeEC2{err: errors.New("should not be called")}
	got, err := Resolve(context.Background(), ec2Only(client), "i-05239d460d79ad389", failSelector(t))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.InstanceID != "i-05239d460d79ad389" {
		t.Fatalf("got %q, want %q", got.InstanceID, "i-05239d460d79ad389")
	}
}

func TestResolve_NotFound(t *testing.T) {
	client := &fakeEC2{output: &ec2.DescribeInstancesOutput{}}
	_, err := Resolve(context.Background(), ec2Only(client), "test-ec2-terraform-minimum", failSelector(t))
	var notFound *NotFoundError
	if !errors.As(err, &notFound) {
		t.Fatalf("got %v, want NotFoundError", err)
	}
}

func TestResolve_SingleMatch(t *testing.T) {
	client := &fakeEC2{output: &ec2.DescribeInstancesOutput{
		Reservations: []types.Reservation{
			{Instances: []types.Instance{
				{InstanceId: aws.String("i-05239d460d79ad389"), Tags: []types.Tag{
					{Key: aws.String("Name"), Value: aws.String("test-ec2-terraform-minimum")},
				}},
			}},
		},
	}}
	got, err := Resolve(context.Background(), ec2Only(client), "test-ec2-terraform-minimum", failSelector(t))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.InstanceID != "i-05239d460d79ad389" {
		t.Fatalf("got %q, want %q", got.InstanceID, "i-05239d460d79ad389")
	}
}

func TestResolve_MultipleMatches_UsesSelector(t *testing.T) {
	client := &fakeEC2{output: &ec2.DescribeInstancesOutput{
		Reservations: []types.Reservation{
			{Instances: []types.Instance{
				{InstanceId: aws.String("i-aaa"), Tags: []types.Tag{{Key: aws.String("Name"), Value: aws.String("dup")}}},
				{InstanceId: aws.String("i-bbb"), Tags: []types.Tag{{Key: aws.String("Name"), Value: aws.String("dup")}}},
			}},
		},
	}}
	selectorCalled := false
	selector := func(name string, candidates []Candidate) (Candidate, error) {
		selectorCalled = true
		if name != "dup" {
			t.Fatalf("got name %q, want %q", name, "dup")
		}
		if len(candidates) != 2 {
			t.Fatalf("got %d candidates, want 2", len(candidates))
		}
		return candidates[1], nil
	}
	got, err := Resolve(context.Background(), ec2Only(client), "dup", selector)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !selectorCalled {
		t.Fatal("selector was not called")
	}
	if got.InstanceID != "i-bbb" {
		t.Fatalf("got %q, want %q", got.InstanceID, "i-bbb")
	}
}

func TestResolve_DescribeInstancesError(t *testing.T) {
	client := &fakeEC2{err: errors.New("boom")}
	_, err := Resolve(context.Background(), ec2Only(client), "test-ec2-terraform-minimum", failSelector(t))
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestToCandidate_LaunchTime(t *testing.T) {
	launched := time.Date(2026, 11, 1, 9, 30, 0, 0, time.UTC)
	c := toCandidate(types.Instance{InstanceId: aws.String("i-aaa"), LaunchTime: &launched})
	if !c.LaunchTime.Equal(launched) {
		t.Fatalf("got %v, want %v", c.LaunchTime, launched)
	}
	if want := launched.Local().Format(launchTimeLayout); c.LaunchedAt() != want {
		t.Fatalf("got %q, want %q", c.LaunchedAt(), want)
	}
}

func TestCandidate_LaunchedAt_Zero(t *testing.T) {
	if got := (Candidate{}).LaunchedAt(); got != "-" {
		t.Fatalf("got %q, want %q", got, "-")
	}
}

func TestResolve_MultipleMatches_SortedByLaunchTimeDesc(t *testing.T) {
	older := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	newer := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	nameTag := []types.Tag{{Key: aws.String("Name"), Value: aws.String("dup")}}
	client := &fakeEC2{output: &ec2.DescribeInstancesOutput{
		Reservations: []types.Reservation{
			{Instances: []types.Instance{
				{InstanceId: aws.String("i-old"), LaunchTime: &older, Tags: nameTag},
				{InstanceId: aws.String("i-none"), Tags: nameTag},
				{InstanceId: aws.String("i-new"), LaunchTime: &newer, Tags: nameTag},
			}},
		},
	}}
	var got []string
	selector := func(_ string, candidates []Candidate) (Candidate, error) {
		for _, c := range candidates {
			got = append(got, c.InstanceID)
		}
		return candidates[0], nil
	}
	if _, err := Resolve(context.Background(), ec2Only(client), "dup", selector); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"i-new", "i-old", "i-none"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
