// Package mediastore publishes admin-uploaded images: to Google Cloud Storage in the cloud, to memory in tests.
package mediastore

import (
	"context"
	"fmt"
	"strings"

	"cloud.google.com/go/storage"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
)

// GCS writes objects to a bucket with Application Default Credentials (the Cloud Run service account in the cloud).
// The bucket is public-read, so the URL is just PublicBase + key.
type GCS struct {
	bucket     *storage.BucketHandle
	publicBase string
}

// NewGCS opens the client. publicBase defaults to https://storage.googleapis.com/<bucket>.
func NewGCS(ctx context.Context, bucket, publicBase string) (*GCS, error) {
	client, err := storage.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("open GCS client: %w", err)
	}
	if publicBase == "" {
		publicBase = "https://storage.googleapis.com/" + bucket
	}
	return &GCS{bucket: client.Bucket(bucket), publicBase: strings.TrimRight(publicBase, "/")}, nil
}

func (g *GCS) Put(ctx context.Context, o port.MediaObject) (string, error) {
	w := g.bucket.Object(o.Key).NewWriter(ctx)
	w.ContentType, w.CacheControl = o.ContentType, o.CacheControl
	if _, err := w.Write(o.Data); err != nil {
		_ = w.Close()
		return "", fmt.Errorf("write %s: %w", o.Key, err)
	}
	if err := w.Close(); err != nil {
		return "", fmt.Errorf("store %s: %w", o.Key, err)
	}
	return g.publicBase + "/" + o.Key, nil
}
