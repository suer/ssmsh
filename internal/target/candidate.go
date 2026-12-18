package target

import (
	"fmt"
	"time"
)

type Kind int

const (
	KindEC2 Kind = iota
	KindECS
)

type ECSContainer struct {
	Cluster   string
	Service   string
	TaskARN   string
	TaskID    string
	Container string
	RuntimeID string
}

// SSMTarget is the Session Manager target of the container, as used by
// `aws ecs execute-command`.
func (c ECSContainer) SSMTarget() string {
	return fmt.Sprintf("ecs:%s_%s_%s", c.Cluster, c.TaskID, c.RuntimeID)
}

type Candidate struct {
	Kind       Kind
	Name       string
	LaunchTime time.Time
	InstanceID string
	ECS        ECSContainer
}

const launchTimeLayout = "2006-01-02 15:04"

func (c Candidate) LaunchedAt() string {
	if c.LaunchTime.IsZero() {
		return "-"
	}
	return c.LaunchTime.Local().Format(launchTimeLayout)
}

func (c Candidate) Label() string {
	if c.Kind == KindECS {
		return fmt.Sprintf("ecs %s/%s task %s container %s", c.ECS.Cluster, c.ECS.Service, c.ECS.TaskID, c.ECS.Container)
	}
	return c.InstanceID
}
