package ops

import (
	"bytes"
	"io"
	"os"
	"syscall"
	"time"
)

// Only aggregate FPM master warnings. Pool names and log text never leave
// the privileged process. A rotated or unreadable log cannot prove health.
func fpmWarnings(now time.Time) (int, int) {
	count, read := 0, 0
	for _, path := range []string{"/var/log/php8.3-fpm.log", "/var/log/php8.4-fpm.log", "/var/log/php8.5-fpm.log"} {
		f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			continue
		}
		info, err := f.Stat()
		if err == nil && info.Mode().IsRegular() {
			const limit = 256 << 10
			data, err := io.ReadAll(io.NewSectionReader(f, max(0, info.Size()-limit), limit))
			if err == nil {
				read++
				count += recentFPMWarnings(data, now)
			}
		}
		f.Close()
	}
	return count, read
}

func recentFPMWarnings(data []byte, now time.Time) int {
	count := 0
	for _, line := range bytes.Split(data, []byte("\n")) {
		if !bytes.Contains(line, []byte("server reached pm.max_children")) || !bytes.HasPrefix(line, []byte("[")) {
			continue
		}
		stamp, _, ok := bytes.Cut(line[1:], []byte("]"))
		if !ok {
			continue
		}
		at, err := time.ParseInLocation("02-Jan-2006 15:04:05", string(stamp), time.Local)
		if err == nil && !at.After(now) && now.Sub(at) < time.Hour {
			count++
		}
	}
	return count
}
