// Package ipc lets other gooru commands talk to a running mount. They meet at a
// socket in a folder that only the user can enter, so other users of the
// computer can neither ask what is mounted nor change it.
package ipc

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gooru.local/internal/config"
	"gooru.local/types"
)

// View is the mount that commands are for.
type View interface {
	GetCurrentQuery() string
	UpdateQuery(expression string) error
	ResolveVirtualPath(path string) (string, bool)
}

func runtimePath(mountID, ext string) (string, error) {
	if mountID == "" || filepath.Base(mountID) != mountID {
		return "", errors.New("invalid mount id")
	}
	runDir, err := config.GetRunDirPath()
	if err != nil {
		return "", fmt.Errorf("could not get runtime directory: %w", err)
	}
	return filepath.Join(runDir, mountID+ext), nil
}

// Register makes a mount known to other gooru commands until it is closed.
// There must be no active mount with the same id.
func Register(info types.MountInfo) (*Registration, error) {
	socket, err := runtimePath(info.ID, ".sock")
	if err != nil {
		return nil, err
	}
	record, err := runtimePath(info.ID, ".json")
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return nil, err
	}
	// Left behind if the previous mount was killed.
	if err := os.Remove(socket); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("could not remove the previous socket: %w", err)
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return nil, fmt.Errorf("could not start IPC listener: %w", err)
	}
	r := &Registration{listener: listener, record: record}
	// The folder is private already; this is for systems that ignore that.
	if err := os.Chmod(socket, 0600); err != nil && runtime.GOOS != "windows" {
		r.Close()
		return nil, fmt.Errorf("could not protect the IPC socket: %w", err)
	}
	if err := os.WriteFile(record, data, 0600); err != nil {
		r.Close()
		return nil, fmt.Errorf("could not write runtime file: %w", err)
	}
	return r, nil
}

// Registration is a mount that others can find.
type Registration struct {
	listener net.Listener
	record   string
}

func (r *Registration) Close() {
	_ = os.Remove(r.record)
	_ = r.listener.Close() // removes the socket
}

// Serve answers commands until the registration is closed.
func (r *Registration) Serve(view View) {
	for {
		conn, err := r.listener.Accept()
		if err != nil {
			return
		}
		go serveConnection(conn, view)
	}
}

func serveConnection(conn net.Conn, view View) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		command, argument, hasArgument := strings.Cut(strings.TrimSpace(line), " ")
		switch {
		case command == "PING":
			fmt.Fprintln(conn, "PONG")
		case command == "GET_QUERY":
			fmt.Fprintf(conn, "OK %s\n", view.GetCurrentQuery())
		case command == "SET_QUERY" && !hasArgument:
			fmt.Fprintln(conn, "ERROR missing query expression")
		case command == "SET_QUERY":
			if err := view.UpdateQuery(argument); err != nil {
				fmt.Fprintf(conn, "ERROR %v\n", err)
			} else {
				fmt.Fprintln(conn, "OK")
			}
		case command == "RESOLVE" && !hasArgument:
			fmt.Fprintln(conn, "ERROR missing virtual path")
		case command == "RESOLVE":
			if path, ok := view.ResolveVirtualPath(argument); ok {
				fmt.Fprintf(conn, "OK %s\n", path)
			} else {
				fmt.Fprintln(conn, "ERROR not found")
			}
		default:
			fmt.Fprintln(conn, "ERROR unknown command")
		}
	}
}

// SendIPCCommand sends a command to a mount and returns the response.
func SendIPCCommand(mountID string, command string) (string, error) {
	socket, err := runtimePath(mountID, ".sock")
	if err != nil {
		return "", err
	}
	conn, err := net.DialTimeout("unix", socket, 2*time.Second)
	if err != nil {
		return "", fmt.Errorf("could not connect to mount process: %w", err)
	}
	defer conn.Close()

	if _, err := conn.Write([]byte(command)); err != nil {
		return "", fmt.Errorf("failed to send command: %w", err)
	}

	response, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}
	return strings.TrimSpace(response), nil
}

// FindActiveMounts scans the runtime directory for active, healthy mount processes.
func FindActiveMounts() ([]types.MountInfo, error) {
	runDir, err := config.GetRunDirPath()
	if err != nil {
		// If the run dir doesn't exist or can't be created, there can be no mounts.
		// This is not an error in the context of just checking.
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("could not get runtime directory: %w", err)
	}

	var mounts []types.MountInfo
	err = filepath.WalkDir(runDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".json") {
			data, err := os.ReadFile(path)
			if err != nil {
				return nil // Skip unreadable files
			}
			var info types.MountInfo
			if err := json.Unmarshal(data, &info); err != nil {
				return nil // Skip malformed files
			}

			// Health check
			resp, err := SendIPCCommand(info.ID, "PING\n")
			if err == nil && resp == "PONG" {
				mounts = append(mounts, info)
			} else {
				// Stale file, clean it up
				_ = os.Remove(path)
			}
		}
		return nil
	})
	return mounts, err
}

// resolveRemoteTargetPath canonicalizes a path for finding a mount point.
func resolveRemoteTargetPath(path string) (string, error) {
	isDriveLetter := false
	if runtime.GOOS == "windows" {
		if len(path) == 2 && path[1] == ':' && ((path[0] >= 'a' && path[0] <= 'z') || (path[0] >= 'A' && path[0] <= 'Z')) {
			isDriveLetter = true
		}
	}

	if isDriveLetter {
		return strings.ToUpper(path), nil
	}

	// For non-drive letters, get the cleaned absolute path.
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("could not resolve path '%s': %w", path, err)
	}
	return filepath.Clean(absPath), nil
}

// FindMountByPath finds an active mount process managing a specific path.
func FindMountByPath(path string) (types.MountInfo, error) {
	canonicalPath, err := resolveRemoteTargetPath(path)
	if err != nil {
		return types.MountInfo{}, err
	}

	mounts, err := FindActiveMounts()
	if err != nil {
		return types.MountInfo{}, err
	}

	for _, mount := range mounts {
		if mount.MountPoint == canonicalPath {
			return mount, nil
		}
	}
	return types.MountInfo{}, fmt.Errorf("no active mount found for path: %s", path)
}
