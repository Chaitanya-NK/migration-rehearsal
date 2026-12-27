package aws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

// SecretIDVariable names the secret. Without it, nobody asks AWS for anything.
const SecretIDVariable = "REHEARSAL_SECRET_ID"

// Secrets is one secret in Secrets Manager. It holds a JSON object, with the names of
// environment variables and their values.
type Secrets struct {
	id     string
	client *secretsmanager.Client
}

// OpenSecrets signs in. The ID is a name such as rehearsal/dev.
func OpenSecrets(ctx context.Context, s Settings, id string) (Secrets, error) {
	cfg, err := connect(ctx, s)
	if err != nil {
		return Secrets{}, err
	}
	return Secrets{id: id, client: secretsmanager.NewFromConfig(cfg)}, nil
}

// Read returns all values. A new secret has none.
func (s Secrets) Read(ctx context.Context) (map[string]string, error) {
	out, err := s.client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: &s.id})
	var missing *types.ResourceNotFoundException
	if errors.As(err, &missing) {
		// AWS says the same for a secret without a value and for no secret at all.
		if _, err := s.client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: &s.id}); err != nil {
			return nil, fmt.Errorf("find the secret %s: %w", s.id, err)
		}
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the secret %s: %w", s.id, err)
	}
	values := map[string]string{}
	if err := json.Unmarshal([]byte(aws.ToString(out.SecretString)), &values); err != nil {
		// The error of the decoder could quote a value.
		return nil, fmt.Errorf("the secret %s must be a JSON object with texts", s.id)
	}
	return values, nil
}

// Write replaces all values. AWS keeps the ones before for a while.
func (s Secrets) Write(ctx context.Context, values map[string]string) error {
	document, err := json.Marshal(values)
	if err != nil {
		return fmt.Errorf("write the secret: %w", err)
	}
	_, err = s.client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{SecretId: &s.id, SecretString: aws.String(string(document))})
	if err != nil {
		return fmt.Errorf("save the secret %s: %w", s.id, err)
	}
	return nil
}

// Fill sets the environment variables that are empty, and returns the names of those
// that had a value of their own already.
func Fill(values map[string]string) (kept []string, err error) {
	for name, value := range values {
		if os.Getenv(name) != "" {
			kept = append(kept, name)
			continue
		}
		if err := os.Setenv(name, value); err != nil {
			return kept, fmt.Errorf("set %s: %w", name, err)
		}
	}
	return kept, nil
}

// LoadEnv gets the secrets of this service, if there is a secret for it. Call it
// before anything reads the environment.
func LoadEnv(ctx context.Context) error {
	id := os.Getenv(SecretIDVariable)
	if id == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	secrets, err := OpenSecrets(ctx, FromEnv(), id)
	if err != nil {
		return err
	}
	values, err := secrets.Read(ctx)
	if err != nil {
		return err
	}
	_, err = Fill(values)
	return err
}
