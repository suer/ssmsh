package target

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/aws/smithy-go"
)

const instanceIDPrefix = "i-"

type Clients struct {
	EC2     EC2API
	ECS     ECSAPI
	Tagging TaggingAPI
}

type Selector func(name string, candidates []Candidate) (Candidate, error)

type NotFoundError struct {
	Name string
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("no running EC2 instance or ECS task found for %q", e.Name)
}

// Resolve looks up running EC2 instances by Name tag and exec-enabled ECS
// containers by their service's Hostname tag, and picks one of them.
func Resolve(ctx context.Context, clients Clients, name string, selector Selector) (Candidate, error) {
	if strings.HasPrefix(name, instanceIDPrefix) {
		return Candidate{Kind: KindEC2, InstanceID: name}, nil
	}

	candidates, err := findAll(ctx, clients, name)
	if err != nil {
		return Candidate{}, err
	}

	switch len(candidates) {
	case 0:
		return Candidate{}, &NotFoundError{Name: name}
	case 1:
		return candidates[0], nil
	default:
		slices.SortStableFunc(candidates, func(a, b Candidate) int {
			return b.LaunchTime.Compare(a.LaunchTime)
		})
		return selector(name, candidates)
	}
}

// findAll searches EC2 and ECS concurrently. Access denied on one side is
// ignored as long as the other side finds something, so that users who only
// use one of them are not bothered by missing permissions for the other.
func findAll(ctx context.Context, clients Clients, name string) ([]Candidate, error) {
	finders := []func() ([]Candidate, error){
		func() ([]Candidate, error) { return findEC2(ctx, clients.EC2, name) },
		func() ([]Candidate, error) { return findECS(ctx, clients.Tagging, clients.ECS, name) },
	}

	results := make([][]Candidate, len(finders))
	errs := make([]error, len(finders))
	var wg sync.WaitGroup
	for i, find := range finders {
		wg.Go(func() { results[i], errs[i] = find() })
	}
	wg.Wait()

	var candidates []Candidate
	var denied []error
	for i := range finders {
		if errs[i] == nil {
			candidates = append(candidates, results[i]...)
			continue
		}
		if !isAccessDenied(errs[i]) {
			return nil, errs[i]
		}
		denied = append(denied, errs[i])
	}
	if len(candidates) == 0 && len(denied) > 0 {
		return nil, errors.Join(denied...)
	}
	return candidates, nil
}

func isAccessDenied(err error) bool {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	switch apiErr.ErrorCode() {
	case "AccessDenied", "AccessDeniedException", "UnauthorizedOperation":
		return true
	}
	return false
}
