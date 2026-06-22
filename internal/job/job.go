package job

import (
	"bufio"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const jobDir = ".cmc"

func ID() string {
	return fmt.Sprintf("%06x", rand.Uint32()&0xffffff) //nolint:gosec
}

func LogPath(id string) string {
	return filepath.Join(jobDir, id+".log")
}

func Detach(args []string) (string, error) {
	if err := os.MkdirAll(jobDir, 0755); err != nil {
		return "", fmt.Errorf("create job dir: %w", err)
	}

	id := ID()
	logPath := LogPath(id)

	logFile, err := os.Create(logPath)
	if err != nil {
		return "", fmt.Errorf("create log: %w", err)
	}

	self, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable: %w", err)
	}

	childArgs := append([]string{self}, args...)
	childArgs = append(childArgs, "--bg-log="+logPath)

	proc, err := os.StartProcess(self, childArgs, &os.ProcAttr{
		Files: []*os.File{os.Stdin, logFile, logFile},
		Sys:   detachSysProcAttr(),
	})
	if err != nil {
		logFile.Close()
		return "", fmt.Errorf("start process: %w", err)
	}
	proc.Release() //nolint
	logFile.Close()

	return id, nil
}

func Tail(logPath string, out io.Writer) error {
	f, err := os.Open(logPath)
	if err != nil {
		return fmt.Errorf("open log %s: %w", logPath, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for {
		for scanner.Scan() {
			line := scanner.Text()
			fmt.Fprintln(out, line)
			if strings.HasPrefix(line, "DONE") || strings.HasPrefix(line, "FAILED") {
				return nil
			}
		}
		if err := scanner.Err(); err != nil {
			return err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func WriteStatus(logPath, status string) {
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, status)
}
