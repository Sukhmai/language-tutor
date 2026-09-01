// Package media owns durable audio-object storage and short-lived playback
// URLs. It deliberately exposes neither bucket names nor long-lived R2
// credentials to callers.
package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const playbackURLTTL = 10 * time.Minute

// R2Config is shared by the API process (which presigns reads) and worker
// (which persists downloaded audio). Empty config intentionally disables the
// durable-audio path for local caption-only development.
type R2Config struct {
	AccountID       string
	Endpoint        string
	AccessKeyID     string
	SecretAccessKey string
	Bucket          string
}

func (c R2Config) Enabled() bool {
	return (c.AccountID != "" || c.Endpoint != "") && c.AccessKeyID != "" && c.SecretAccessKey != "" && c.Bucket != ""
}

func ConfigFromEnv(getenv func(string) string) R2Config {
	return R2Config{
		AccountID:       getenv("R2_ACCOUNT_ID"),
		Endpoint:        getenv("R2_ENDPOINT"),
		AccessKeyID:     getenv("R2_ACCESS_KEY_ID"),
		SecretAccessKey: getenv("R2_SECRET_ACCESS_KEY"),
		Bucket:          firstNonEmpty(getenv("R2_BUCKET_NAME"), getenv("R2_BUCKET")),
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

type StoredObject struct {
	Key         string
	ContentType string
	ByteSize    int64
	SHA256      string
}

type Store interface {
	StoreFile(context.Context, string, string) (*StoredObject, error)
	PresignGet(context.Context, string, time.Duration) (string, error)
	// PutBytes stores data at an exact caller-chosen key (unlike StoreFile,
	// which content-addresses under a prefix). Used for transient objects the
	// caller intends to reference by a known name and delete later.
	PutBytes(ctx context.Context, key string, data []byte, contentType string) (*StoredObject, error)
	// Delete removes one object. It is not an error to delete a key that is
	// already gone.
	Delete(ctx context.Context, key string) error
	// GetBytes reads a whole object into memory. Intended for small transient
	// objects and background jobs, not playback.
	GetBytes(ctx context.Context, key string) ([]byte, error)
}

type R2Store struct {
	bucket  string
	client  *s3.Client
	presign *s3.PresignClient
}

func NewR2Store(ctx context.Context, c R2Config) (*R2Store, error) {
	if !c.Enabled() {
		return nil, fmt.Errorf("R2 requires R2_ACCOUNT_ID or R2_ENDPOINT, R2_ACCESS_KEY_ID, R2_SECRET_ACCESS_KEY, and R2_BUCKET_NAME")
	}
	endpoint := c.Endpoint
	if endpoint == "" {
		endpoint = "https://" + c.AccountID + ".r2.cloudflarestorage.com"
	}
	awsConfig, err := config.LoadDefaultConfig(ctx,
		config.WithRegion("auto"),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(c.AccessKeyID, c.SecretAccessKey, "")),
	)
	if err != nil {
		return nil, fmt.Errorf("load R2 config: %w", err)
	}
	client := s3.NewFromConfig(awsConfig, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(endpoint)
		o.UsePathStyle = true
	})
	return &R2Store{bucket: c.Bucket, client: client, presign: s3.NewPresignClient(client)}, nil
}

func (s *R2Store) StoreFile(ctx context.Context, localPath, keyPrefix string) (*StoredObject, error) {
	f, err := os.Open(localPath)
	if err != nil {
		return nil, fmt.Errorf("open audio: %w", err)
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat audio: %w", err)
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return nil, fmt.Errorf("hash audio: %w", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("rewind audio: %w", err)
	}

	ext := strings.ToLower(filepath.Ext(localPath))
	contentType := mime.TypeByExtension(ext)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	key := strings.TrimSuffix(keyPrefix, "/") + "/" + digest + ext
	_, err = s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(key),
		Body:        f,
		ContentType: aws.String(contentType),
	})
	if err != nil {
		return nil, fmt.Errorf("put audio in R2: %w", err)
	}
	return &StoredObject{Key: key, ContentType: contentType, ByteSize: stat.Size(), SHA256: digest}, nil
}

func (s *R2Store) PutBytes(ctx context.Context, key string, data []byte, contentType string) (*StoredObject, error) {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	digest := sha256.Sum256(data)
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(data),
		ContentType: aws.String(contentType),
	})
	if err != nil {
		return nil, fmt.Errorf("put object in R2: %w", err)
	}
	return &StoredObject{
		Key:         key,
		ContentType: contentType,
		ByteSize:    int64(len(data)),
		SHA256:      hex.EncodeToString(digest[:]),
	}, nil
}

func (s *R2Store) Delete(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("delete object in R2: %w", err)
	}
	return nil
}

func (s *R2Store) GetBytes(ctx context.Context, key string) ([]byte, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, fmt.Errorf("get object from R2: %w", err)
	}
	defer out.Body.Close()
	data, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, fmt.Errorf("read object body: %w", err)
	}
	return data, nil
}

func (s *R2Store) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	if ttl <= 0 || ttl > 7*24*time.Hour {
		ttl = playbackURLTTL
	}
	request, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", fmt.Errorf("presign R2 playback: %w", err)
	}
	return request.URL, nil
}
