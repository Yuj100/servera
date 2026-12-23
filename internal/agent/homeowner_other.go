//go:build !linux

package agent

import (
	"io/fs"
	"math"
)

func fileOwner(fs.FileInfo) (uid, gid int) { return 0, 0 }
func roomAt(string) int64                  { return math.MaxInt64 }
func syncAll()                             {}
