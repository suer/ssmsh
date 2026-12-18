package target

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type EC2API interface {
	DescribeInstances(ctx context.Context, params *ec2.DescribeInstancesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error)
}

func findEC2(ctx context.Context, client EC2API, name string) ([]Candidate, error) {
	input := &ec2.DescribeInstancesInput{
		Filters: []types.Filter{
			{Name: aws.String("tag:Name"), Values: []string{name}},
			{Name: aws.String("instance-state-name"), Values: []string{"running"}},
		},
	}

	var candidates []Candidate
	paginator := ec2.NewDescribeInstancesPaginator(client, input)
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("describe instances: %w", err)
		}
		for _, r := range page.Reservations {
			for _, inst := range r.Instances {
				candidates = append(candidates, toCandidate(inst))
			}
		}
	}
	return candidates, nil
}

func toCandidate(inst types.Instance) Candidate {
	c := Candidate{Kind: KindEC2, InstanceID: aws.ToString(inst.InstanceId)}
	if inst.LaunchTime != nil {
		c.LaunchTime = *inst.LaunchTime
	}
	for _, tag := range inst.Tags {
		if aws.ToString(tag.Key) == "Name" {
			c.Name = aws.ToString(tag.Value)
		}
	}
	return c
}
