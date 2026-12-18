package target

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	tagging "github.com/aws/aws-sdk-go-v2/service/resourcegroupstaggingapi"
	taggingtypes "github.com/aws/aws-sdk-go-v2/service/resourcegroupstaggingapi/types"
)

const (
	hostnameTagKey     = "Hostname"
	statusRunning      = "RUNNING"
	describeTasksLimit = 100
)

type ECSAPI interface {
	ListTasks(ctx context.Context, params *ecs.ListTasksInput, optFns ...func(*ecs.Options)) (*ecs.ListTasksOutput, error)
	DescribeTasks(ctx context.Context, params *ecs.DescribeTasksInput, optFns ...func(*ecs.Options)) (*ecs.DescribeTasksOutput, error)
}

type TaggingAPI interface {
	GetResources(ctx context.Context, params *tagging.GetResourcesInput, optFns ...func(*tagging.Options)) (*tagging.GetResourcesOutput, error)
}

type ecsService struct {
	Cluster string
	Name    string
}

func findECS(ctx context.Context, taggingClient TaggingAPI, ecsClient ECSAPI, name string) ([]Candidate, error) {
	services, err := findServicesByHostname(ctx, taggingClient, name)
	if err != nil {
		return nil, err
	}

	var candidates []Candidate
	for _, svc := range services {
		c, err := findExecutableContainers(ctx, ecsClient, svc, name)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, c...)
	}
	return candidates, nil
}

func findServicesByHostname(ctx context.Context, client TaggingAPI, name string) ([]ecsService, error) {
	input := &tagging.GetResourcesInput{
		ResourceTypeFilters: []string{"ecs:service"},
		TagFilters:          []taggingtypes.TagFilter{{Key: aws.String(hostnameTagKey), Values: []string{name}}},
	}

	var services []ecsService
	paginator := tagging.NewGetResourcesPaginator(client, input)
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("get ECS services by %s tag: %w", hostnameTagKey, err)
		}
		for _, m := range page.ResourceTagMappingList {
			if svc, ok := parseServiceARN(aws.ToString(m.ResourceARN)); ok {
				services = append(services, svc)
			}
		}
	}
	return services, nil
}

// parseServiceARN accepts both arn:...:service/<cluster>/<service> and the
// legacy arn:...:service/<service>, which belongs to the default cluster.
func parseServiceARN(arn string) (ecsService, bool) {
	_, resource, ok := strings.Cut(arn, ":service/")
	if !ok || resource == "" {
		return ecsService{}, false
	}
	cluster, name, ok := strings.Cut(resource, "/")
	if !ok {
		return ecsService{Cluster: "default", Name: resource}, true
	}
	return ecsService{Cluster: cluster, Name: name}, true
}

func findExecutableContainers(ctx context.Context, client ECSAPI, svc ecsService, name string) ([]Candidate, error) {
	var taskARNs []string
	paginator := ecs.NewListTasksPaginator(client, &ecs.ListTasksInput{
		Cluster:       aws.String(svc.Cluster),
		ServiceName:   aws.String(svc.Name),
		DesiredStatus: ecstypes.DesiredStatusRunning,
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list tasks of %s/%s: %w", svc.Cluster, svc.Name, err)
		}
		taskARNs = append(taskARNs, page.TaskArns...)
	}

	var candidates []Candidate
	for chunk := range slices.Chunk(taskARNs, describeTasksLimit) {
		out, err := client.DescribeTasks(ctx, &ecs.DescribeTasksInput{
			Cluster: aws.String(svc.Cluster),
			Tasks:   chunk,
		})
		if err != nil {
			return nil, fmt.Errorf("describe tasks of %s/%s: %w", svc.Cluster, svc.Name, err)
		}
		for _, task := range out.Tasks {
			candidates = append(candidates, taskCandidates(task, svc, name)...)
		}
	}
	return candidates, nil
}

func taskCandidates(task ecstypes.Task, svc ecsService, name string) []Candidate {
	if !task.EnableExecuteCommand || aws.ToString(task.LastStatus) != statusRunning {
		return nil
	}
	taskARN := aws.ToString(task.TaskArn)
	taskID := taskARN[strings.LastIndex(taskARN, "/")+1:]

	var candidates []Candidate
	for _, ctr := range task.Containers {
		if !execAgentRunning(ctr) || aws.ToString(ctr.RuntimeId) == "" {
			continue
		}
		c := Candidate{
			Kind: KindECS,
			Name: name,
			ECS: ECSContainer{
				Cluster:   svc.Cluster,
				Service:   svc.Name,
				TaskARN:   taskARN,
				TaskID:    taskID,
				Container: aws.ToString(ctr.Name),
				RuntimeID: aws.ToString(ctr.RuntimeId),
			},
		}
		if task.CreatedAt != nil {
			c.LaunchTime = *task.CreatedAt
		}
		candidates = append(candidates, c)
	}
	return candidates
}

func execAgentRunning(ctr ecstypes.Container) bool {
	for _, agent := range ctr.ManagedAgents {
		if agent.Name == ecstypes.ManagedAgentNameExecuteCommandAgent && aws.ToString(agent.LastStatus) == statusRunning {
			return true
		}
	}
	return false
}
