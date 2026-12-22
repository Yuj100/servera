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
		"s3 put x: 503 Slow Down.":                                                                            "s3 put x: 503 Slow Down",
	} {
		if got := storageReason(answer); got != want {
			t.Errorf("%q: %q, want %q", answer, got, want)
		}
	}
}
