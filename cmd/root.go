package cmd

import (
	"errors"
	"fmt"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/resourcegroupstaggingapi"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/spf13/cobra"

	"github.com/suer/ssmsh/internal/awsconfig"
	"github.com/suer/ssmsh/internal/session"
	"github.com/suer/ssmsh/internal/target"
)

// ErrNoArgs means the usage was shown because nothing was specified.
var ErrNoArgs = errors.New("no arguments")

var (
	flagProfile      string
	flagRegion       string
	flagCommand      string
	flagLocalForward string
)

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "ssmsh <name-or-instance-id>",
		Short: "Log in to an EC2 instance or ECS container via AWS SSM Session Manager",
		Example: `  # Log in by instance ID
  ssmsh i-0123456789abcdef0

  # Log in by EC2 Name tag or ECS service Hostname tag
  ssmsh web-server-01

  # Run a command and exit
  ssmsh web-server-01 -c "uname -a"

  # Forward local port 10080 to port 80 on the instance
  ssmsh web-server-01 -L 10080:80

  # Specify profile and region
  ssmsh web-server-01 --profile myprofile --region ap-northeast-1`,
		Args:          validateArgs,
		SilenceErrors: true,
		RunE:          runLogin,
		Version:       version(),
	}
	root.Flags().StringVar(&flagProfile, "profile", "", "AWS `profile` name")
	root.Flags().StringVar(&flagRegion, "region", "", "AWS `region`")
	root.Flags().StringVarP(&flagCommand, "command", "c", "", "Run `command` instead of an interactive shell")
	root.Flags().StringVarP(&flagLocalForward, "local-forward", "L", "", "Forward a local port to a remote port on the instance (`local:remote`)")
	return root
}

func validateArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 && cmd.Flags().NFlag() == 0 {
		return ErrNoArgs
	}
	return cobra.ExactArgs(1)(cmd, args)
}

func Execute() error {
	return newRootCmd().Execute()
}

func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

func runLogin(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	name := args[0]

	if flagCommand != "" && flagLocalForward != "" {
		return fmt.Errorf("--command and --local-forward cannot be used together")
	}

	var localPort, remotePort int
	if flagLocalForward != "" {
		var err error
		localPort, remotePort, err = parseLocalForward(flagLocalForward)
		if err != nil {
			return err
		}
	}

	// Input is valid from here on; runtime errors should not dump the usage.
	cmd.SilenceUsage = true

	if err := session.CheckPluginInstalled(); err != nil {
		return err
	}
	session.WarnOutdatedPlugin(ctx, cmd.ErrOrStderr())

	cfg, err := awsconfig.Load(ctx, flagProfile, flagRegion)
	if err != nil {
		return fmt.Errorf("load AWS config: %w", err)
	}
	if cfg.Region == "" {
		return fmt.Errorf("AWS region is not resolved, specify --region or set AWS_REGION")
	}

	ecsClient := ecs.NewFromConfig(cfg)
	selected, err := target.Resolve(ctx, target.Clients{
		EC2:     ec2.NewFromConfig(cfg),
		ECS:     ecsClient,
		Tagging: resourcegroupstaggingapi.NewFromConfig(cfg),
	}, name, target.InteractiveSelector())
	if err != nil {
		return err
	}

	if selected.Kind == target.KindECS && flagLocalForward == "" {
		return session.Exec(ctx, ecsClient, session.ExecOptions{
			Cluster:   selected.ECS.Cluster,
			TaskARN:   selected.ECS.TaskARN,
			Container: selected.ECS.Container,
			SSMTarget: selected.ECS.SSMTarget(),
			Command:   flagCommand,
			Profile:   flagProfile,
			Region:    cfg.Region,
			Endpoint:  serviceEndpoint(cfg, "ecs"),
		})
	}

	ssmTarget := selected.InstanceID
	if selected.Kind == target.KindECS {
		ssmTarget = selected.ECS.SSMTarget()
	}
	return session.Start(ctx, ssm.NewFromConfig(cfg), session.StartOptions{
		Target:     ssmTarget,
		Command:    flagCommand,
		LocalPort:  localPort,
		RemotePort: remotePort,
		Profile:    flagProfile,
		Region:     cfg.Region,
		Endpoint:   serviceEndpoint(cfg, "ssm"),
	})
}

func serviceEndpoint(cfg aws.Config, service string) string {
	return fmt.Sprintf("https://%s.%s.amazonaws.com", service, cfg.Region)
}

func parseLocalForward(spec string) (local, remote int, err error) {
	localStr, remoteStr, ok := strings.Cut(spec, ":")
	if !ok {
		return 0, 0, fmt.Errorf("invalid --local-forward %q, want local:remote", spec)
	}

	local, err = strconv.Atoi(localStr)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid local port in --local-forward %q: %w", spec, err)
	}
	remote, err = strconv.Atoi(remoteStr)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid remote port in --local-forward %q: %w", spec, err)
	}
	if local < 1 || local > 65535 || remote < 1 || remote > 65535 {
		return 0, 0, fmt.Errorf("ports in --local-forward %q must be between 1 and 65535", spec)
	}
	return local, remote, nil
}
