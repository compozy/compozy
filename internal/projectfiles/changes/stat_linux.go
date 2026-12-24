package changes

import (
	"fmt"
	"os"
	"syscall"
	"time"
)

func statIdentity(_ *os.File, info os.FileInfo) (string, time.Time, error) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		identity := fmt.Sprintf("%d:%d:%d", st.Ino, st.Ctim.Sec, st.Ctim.Nsec)
		return identity, time.Unix(st.Ctim.Unix()), nil
	}
	return "", time.Time{}, nil
}
