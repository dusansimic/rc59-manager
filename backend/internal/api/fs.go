package api

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
)

type fsServer struct{}

func (fsServer) GetHome(ctx context.Context, _ *connect.Request[rcmv1.GetHomeRequest]) (*connect.Response[rcmv1.GetHomeResponse], error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, internalErr(ctx, "GetHome", err)
	}
	return connect.NewResponse(&rcmv1.GetHomeResponse{Home: home}), nil
}

func (fsServer) ListDir(ctx context.Context, req *connect.Request[rcmv1.ListDirRequest]) (*connect.Response[rcmv1.ListDirResponse], error) {
	p := req.Msg.GetPath()
	if p == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, internalErr(ctx, "ListDir", err)
		}
		p = home
	}
	if !filepath.IsAbs(p) || strings.ContainsRune(p, 0) {
		return nil, invalid("path must be absolute")
	}
	resp, err := listDir(filepath.Clean(p), req.Msg.GetShowHidden())
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, notFound("folder")
		case errors.Is(err, fs.ErrPermission):
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("no permission to read this folder"))
		case errors.Is(err, errNotDir):
			return nil, invalid("not a folder")
		}
		return nil, internalErr(ctx, "ListDir", err)
	}
	return connect.NewResponse(resp), nil
}

var errNotDir = errors.New("not a directory")

func listDir(dir string, hidden bool) (*rcmv1.ListDirResponse, error) {
	st, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, errNotDir
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	resp := &rcmv1.ListDirResponse{Path: dir}
	if parent := filepath.Dir(dir); parent != dir {
		resp.Parent = parent
	}
	for _, de := range des {
		name := de.Name()
		if !hidden && strings.HasPrefix(name, ".") {
			continue
		}
		info, err := de.Info()
		if err != nil {
			continue // removed while we read
		}
		e := &rcmv1.FsEntry{Name: name, Size: info.Size(), Mtime: timestamppb.New(info.ModTime())}
		e.IsSymlink = info.Mode()&fs.ModeSymlink != 0
		if e.IsSymlink {
			// Show the target type; a broken link stays a file.
			if t, err := os.Stat(filepath.Join(dir, name)); err == nil {
				e.IsDir, e.Size, e.Mtime = t.IsDir(), t.Size(), timestamppb.New(t.ModTime())
			}
		} else {
			e.IsDir = info.IsDir()
		}
		resp.Entries = append(resp.Entries, e)
	}
	slices.SortFunc(resp.Entries, func(a, b *rcmv1.FsEntry) int {
		if a.IsDir != b.IsDir {
			if a.IsDir {
				return -1
			}
			return 1
		}
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	return resp, nil
}
