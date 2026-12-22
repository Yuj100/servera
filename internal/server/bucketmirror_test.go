package server

import "testing"

// What storages answer, as the offsite package and the S3 client write it.
func TestStorageReason(t *testing.T) {
	for answer, want := range map[string]string{
		"connect box:23: dial tcp 10.0.0.1:23: i/o timeout":                                                   "the other storage does not answer",
		"connect box:23: dial tcp: lookup box: no such host":                                                  "the other storage cannot be reached",
		"ssh box:23: ssh: handshake failed: ssh: unable to authenticate, attempted methods [none password]":   "the other storage refuses access",
		"copy a.pdf: s3 put servera/a.pdf: Access Denied.":                                                    "the other storage refuses access",
		"copy a.pdf: sftp write: write |1: broken pipe":                                                       "the other storage cannot be reached",
		"copy a.pdf: sftp write: no space left on device":                                                     "the other storage is full",
		`Get "http://storage:3900/uploads/?list-type=2": dial tcp 10.0.0.2:3900: connect: connection refused`: "the storage here cannot be reached",
		`read manifest: Get "http://box:9000/backups/": dial tcp 10.0.0.1:9000: connect: connection refused`:  "the other storage cannot be reached",
		"read a.pdf: decrypt buckets/1/2/objects/9f.age: failed to read header: unexpected EOF":               "the other storage cannot be reached",
		`object storage: POST /v2/AllowBucketKey: 404 Not Found: {"code":"NoSuchBucket"}`:                     "the storage here no longer has the bucket",
		"copy a.pdf: s3 put x: 503 Slow Down.":                                                                "503 Slow Down",
		"copy a.pdf: s3 put x: Forbidden: No such key: GK1":                                                   "the other storage refuses access",
		"read manifest: The specified bucket does not exist":                                                  "the other storage no longer has the bucket",
		"checksum mismatch": "checksum mismatch",
		emptiedBucket + "3 objects: restore them if they are lost": "the bucket is empty, but its backup has 3 objects: restore them if they are lost",
	} {
		if got := storageReason(answer); got != want {
			t.Errorf("%q: %q, want %q", answer, got, want)
		}
	}
}
