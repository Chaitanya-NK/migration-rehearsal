// Package aws talks to Amazon Web Services.
package aws

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/ec2rolecreds"
	"github.com/aws/aws-sdk-go-v2/feature/ec2/imds"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

// ServerRole is the profile of a server at AWS. The machine then gets its access from its
// own role, so no key is stored anywhere.
const ServerRole = "server-role"

// Settings say which account to use. They have names of their own, because the usual
// AWS_ variables may belong to another account, such as the one of an employer.
type Settings struct {
	Region string
	// Profile is ServerRole, or a profile in ConfigFile. The file is for a person who has
	// signed in on their own machine.
	Profile    string
	ConfigFile string
	// Account is the only one that we may touch.
	Account string
}

// FromEnv reads the settings.
func FromEnv() Settings {
	return Settings{
		Region: os.Getenv("REHEARSAL_AWS_REGION"), Profile: os.Getenv("REHEARSAL_AWS_PROFILE"),
		ConfigFile: os.Getenv("REHEARSAL_AWS_CONFIG_FILE"), Account: os.Getenv("REHEARSAL_AWS_ACCOUNT"),
	}
}

// connect signs in, and makes sure that this is the right account before we use it.
func connect(ctx context.Context, s Settings) (aws.Config, error) {
	if s.Region == "" || s.Account == "" {
		return aws.Config{}, errors.New("set REHEARSAL_AWS_REGION and REHEARSAL_AWS_ACCOUNT")
	}
	options := []func(*config.LoadOptions) error{config.WithRegion(s.Region)}
	if s.Profile != "" && s.Profile != ServerRole { // it then wins over keys in the AWS_ variables
		options = append(options, config.WithSharedConfigProfile(s.Profile))
	}
	if s.ConfigFile != "" {
		options = append(options, config.WithSharedConfigFiles([]string{s.ConfigFile}), config.WithSharedCredentialsFiles([]string{}))
	}
	cfg, err := config.LoadDefaultConfig(ctx, options...)
	if err != nil {
		return aws.Config{}, fmt.Errorf("read the AWS settings: %w", err)
	}
	if s.Profile == ServerRole {
		cfg.Credentials = aws.NewCredentialsCache(ec2rolecreds.New(func(o *ec2rolecreds.Options) {
			o.Client = imds.NewFromConfig(cfg)
		}))
	}
	who, err := sts.NewFromConfig(cfg).GetCallerIdentity(ctx, nil)
	if err != nil {
		if s.Profile != "" && s.Profile != ServerRole {
			return aws.Config{}, fmt.Errorf(`sign in to AWS (your session may be over; try "make aws-login"): %w`, err)
		}
		return aws.Config{}, fmt.Errorf("sign in to AWS: %w", err)
	}
	if got := aws.ToString(who.Account); got != s.Account {
		return aws.Config{}, fmt.Errorf("this is the AWS account %s, but REHEARSAL_AWS_ACCOUNT allows only %s", got, s.Account)
	}
	return cfg, nil
}
