package store

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// S3ArchiveConfig configures path-style S3 Parquet archival (e.g. HIVE Garage buckets).
type S3ArchiveConfig struct {
	Endpoint    string
	Bucket      string
	Region      string
	AccessKey   string
	SecretKey   string
	Prefix      string
	DeleteLocal bool
}

// Enabled reports whether the minimum S3 upload configuration is present.
func (c S3ArchiveConfig) Enabled() bool {
	return strings.TrimSpace(c.Endpoint) != "" &&
		strings.TrimSpace(c.Bucket) != "" &&
		strings.TrimSpace(c.AccessKey) != "" &&
		strings.TrimSpace(c.SecretKey) != ""
}

// UploadParquetDir uploads all *.parquet files in dir using path-style AWS Signature V4 PUT.
// When cfg.DeleteLocal is true, each local file is removed after a verified 200/204 upload.
func UploadParquetDir(ctx context.Context, cfg S3ArchiveConfig, dir string) ([]string, error) {
	if !cfg.Enabled() {
		return nil, nil
	}
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = "garage"
	}
	base, err := url.Parse(strings.TrimSuffix(strings.TrimSpace(cfg.Endpoint), "/"))
	if err != nil {
		return nil, fmt.Errorf("invalid S3 endpoint: %w", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	prefix := strings.Trim(strings.TrimSpace(cfg.Prefix), "/")
	client := &http.Client{Timeout: 60 * time.Second}
	var uploaded []string

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".parquet") {
			continue
		}
		localPath := filepath.Join(dir, e.Name())
		body, err := os.ReadFile(localPath)
		if err != nil {
			return uploaded, err
		}
		key := e.Name()
		if prefix != "" {
			key = prefix + "/" + key
		}
		reqURL := fmt.Sprintf("%s/%s/%s", strings.TrimSuffix(base.String(), "/"), cfg.Bucket, key)
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, reqURL, bytes.NewReader(body))
		if err != nil {
			return uploaded, err
		}
		req.ContentLength = int64(len(body))
		req.Header.Set("Content-Type", "application/octet-stream")
		signS3V4(req, body, cfg.AccessKey, cfg.SecretKey, region, time.Now().UTC())

		res, err := client.Do(req)
		if err != nil {
			return uploaded, fmt.Errorf("s3 upload %s failed: %w", key, err)
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusNoContent && res.StatusCode != http.StatusCreated {
			return uploaded, fmt.Errorf("s3 upload %s returned HTTP %d", key, res.StatusCode)
		}
		if cfg.DeleteLocal {
			_ = os.Remove(localPath)
		}
		uploaded = append(uploaded, key)
	}
	return uploaded, nil
}

func signS3V4(req *http.Request, payload []byte, accessKey, secretKey, region string, now time.Time) {
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sha256Hex(payload)

	req.Header.Set("Host", req.URL.Host)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	req.Header.Set("x-amz-date", amzDate)

	canonicalURI := req.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n", req.URL.Host, payloadHash, amzDate)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		req.URL.RawQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKey, scope, signedHeaders, signature)
	req.Header.Set("Authorization", authHeader)
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}
