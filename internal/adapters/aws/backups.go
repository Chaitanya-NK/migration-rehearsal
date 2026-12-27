package aws

import (
	"context"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// backupKey is the only file in the bucket. Every backup is a new version of it, so
// S3 can delete old ones by itself and still never deletes the newest.
const backupKey = "rehearsal.dump"

// Backups keeps copies of a database in S3.
type Backups struct {
	bucket  string
	account string
	client  *s3.Client
}

// Backup is one copy.
type Backup struct {
	ID   string
	Made time.Time
	Size int64
}

// OpenBackups signs in.
func OpenBackups(ctx context.Context, s Settings, bucket string) (Backups, error) {
	cfg, err := connect(ctx, s)
	if err != nil {
		return Backups{}, err
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.UsePathStyle = cfg.BaseEndpoint != nil // a stand-in for S3 has no names for buckets
	})
	return Backups{bucket: bucket, account: s.Account, client: client}, nil
}

// Save uploads a copy. S3 checks that it arrived complete.
func (b Backups) Save(ctx context.Context, dump io.ReadSeeker) error {
	_, err := b.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &b.bucket, Key: aws.String(backupKey), Body: dump, ExpectedBucketOwner: &b.account,
		ChecksumAlgorithm: types.ChecksumAlgorithmSha256,
	})
	if err != nil {
		return fmt.Errorf("save the backup in %s: %w", b.bucket, err)
	}
	return nil
}

// List returns all copies, the newest first.
func (b Backups) List(ctx context.Context) ([]Backup, error) {
	var all []Backup
	pages := s3.NewListObjectVersionsPaginator(b.client, &s3.ListObjectVersionsInput{
		Bucket: &b.bucket, Prefix: aws.String(backupKey), ExpectedBucketOwner: &b.account,
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list the backups in %s: %w", b.bucket, err)
		}
		for _, v := range page.Versions {
			if aws.ToString(v.Key) == backupKey {
				all = append(all, Backup{ID: aws.ToString(v.VersionId), Made: aws.ToTime(v.LastModified).UTC(), Size: aws.ToInt64(v.Size)})
			}
		}
	}
	slices.SortStableFunc(all, func(x, y Backup) int { return y.Made.Compare(x.Made) })
	return all, nil
}

// Load writes a copy to w.
func (b Backups) Load(ctx context.Context, backup Backup, w io.Writer) error {
	out, err := b.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: &b.bucket, Key: aws.String(backupKey), VersionId: &backup.ID, ExpectedBucketOwner: &b.account,
		ChecksumMode: types.ChecksumModeEnabled,
	})
	if err != nil {
		return fmt.Errorf("get the backup from %s: %w", b.bucket, err)
	}
	defer func() { _ = out.Body.Close() }()
	if _, err := io.Copy(w, out.Body); err != nil { // also fails if the checksum is wrong
		return fmt.Errorf("download the backup: %w", err)
	}
	return nil
}
