package envd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"

	pb "agentrally/orchestrator/internal/envdpb/filesystem"
	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func entry(path string) (*pb.EntryInfo, error) {
	linfo, err := os.Lstat(path)
	if err != nil {
		return nil, fileError(err)
	}
	info := linfo
	target := ""
	symlink := linfo.Mode()&os.ModeSymlink != 0
	if symlink {
		target, err = os.Readlink(path)
		if err != nil {
			return nil, fileError(err)
		}
		info, err = os.Stat(path)
		if err != nil {
			info = linfo
		}
	}
	typ := pb.FileType_FILE_TYPE_FILE
	if info.IsDir() {
		typ = pb.FileType_FILE_TYPE_DIRECTORY
	} else if info.Mode()&os.ModeSymlink != 0 {
		typ = pb.FileType_FILE_TYPE_SYMLINK
	}
	out := &pb.EntryInfo{Name: filepath.Base(path), Path: path, Type: typ, Size: info.Size(), Mode: uint32(info.Mode().Perm()), Permissions: info.Mode().String()[1:], ModifiedTime: timestamppb.New(info.ModTime()), IsSymlink: symlink}
	if symlink {
		out.SymlinkTarget = &target
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		out.Owner = strconv.FormatUint(uint64(st.Uid), 10)
		out.Group = strconv.FormatUint(uint64(st.Gid), 10)
		if u, e := user.LookupId(out.Owner); e == nil {
			out.Owner = u.Username
		}
		if g, e := user.LookupGroupId(out.Group); e == nil {
			out.Group = g.Name
		}
	}
	return out, nil
}
func (s *Server) Stat(ctx context.Context, r *connect.Request[pb.StatRequest]) (*connect.Response[pb.StatResponse], error) {
	p, err := s.path(r.Msg.Path)
	if err != nil {
		return nil, err
	}
	v, err := entry(p)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&pb.StatResponse{Entry: v}), nil
}
func (s *Server) MakeDir(ctx context.Context, r *connect.Request[pb.MakeDirRequest]) (*connect.Response[pb.MakeDirResponse], error) {
	p, err := s.path(r.Msg.Path)
	if err != nil {
		return nil, err
	}
	if _, err = os.Stat(p); err == nil {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("Path already exists"))
	}
	if err = os.MkdirAll(p, 0700); err != nil {
		return nil, fileError(err)
	}
	v, err := entry(p)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&pb.MakeDirResponse{Entry: v}), nil
}
func (s *Server) Move(ctx context.Context, r *connect.Request[pb.MoveRequest]) (*connect.Response[pb.MoveResponse], error) {
	src, err := s.path(r.Msg.Source)
	if err != nil {
		return nil, err
	}
	dst, err := s.path(r.Msg.Destination)
	if err != nil {
		return nil, err
	}
	if err = os.Rename(src, dst); err != nil {
		return nil, fileError(err)
	}
	v, err := entry(dst)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&pb.MoveResponse{Entry: v}), nil
}
func (s *Server) Remove(ctx context.Context, r *connect.Request[pb.RemoveRequest]) (*connect.Response[pb.RemoveResponse], error) {
	p, err := s.path(r.Msg.Path)
	if err != nil {
		return nil, err
	}
	if _, err = os.Lstat(p); err != nil {
		return nil, fileError(err)
	}
	if err = os.RemoveAll(p); err != nil {
		return nil, fileError(err)
	}
	return connect.NewResponse(&pb.RemoveResponse{}), nil
}
func (s *Server) ListDir(ctx context.Context, r *connect.Request[pb.ListDirRequest]) (*connect.Response[pb.ListDirResponse], error) {
	p, err := s.path(r.Msg.Path)
	if err != nil {
		return nil, err
	}
	depth := r.Msg.Depth
	if depth == 0 {
		depth = 1
	}
	if depth > 32 {
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("Directory depth limit exceeded"))
	}
	info, err := os.Stat(p)
	if err != nil {
		return nil, fileError(err)
	}
	if !info.IsDir() {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Path is not a directory"))
	}
	out := &pb.ListDirResponse{Entries: []*pb.EntryInfo{}}
	var visit func(string, uint32) error
	visit = func(dir string, left uint32) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return fileError(err)
		}
		for _, e := range entries {
			if len(out.Entries) >= 1024 {
				return connect.NewError(connect.CodeResourceExhausted, errors.New("Directory entry limit exceeded"))
			}
			path := filepath.Join(dir, e.Name())
			v, err := entry(path)
			if err != nil {
				return err
			}
			out.Entries = append(out.Entries, v)
			if proto.Size(out) > 1<<20 {
				return connect.NewError(connect.CodeResourceExhausted, errors.New("Directory response limit exceeded"))
			}
			if e.IsDir() && left > 1 {
				if err = visit(path, left-1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err = visit(p, depth); err != nil {
		return nil, err
	}
	return connect.NewResponse(out), nil
}
func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	path, err := s.path(r.URL.Query().Get("path"))
	if err != nil {
		s.fail(w, r, connect.CodeInvalidArgument, "Path required")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		s.fail(w, r, connect.CodeOf(fileError(err)), "File unavailable")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		s.fail(w, r, connect.CodeInvalidArgument, "Path must be a regular file")
		return
	}
	if info.Size() > s.cfg.Limits.MaxFileBytes {
		s.fail(w, r, connect.CodeResourceExhausted, "File size limit exceeded")
		return
	}
	// Copy exactly the observed length; concurrent growth cannot bypass the cap.
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.WriteHeader(200)
	if _, err = io.CopyN(w, f, info.Size()); err != nil {
		panic(http.ErrAbortHandler)
	}
}
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	reader, err := r.MultipartReader()
	if err != nil {
		s.fail(w, r, connect.CodeInvalidArgument, "Multipart upload required")
		return
	}
	type uploaded struct {
		Path string `json:"path"`
		Name string `json:"name"`
		Type string `json:"type"`
	}
	out := []uploaded{}
	count := 0
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			s.fail(w, r, connect.CodeResourceExhausted, "Upload failed or exceeds limit")
			return
		}
		count++
		if count > 128 {
			part.Close()
			s.fail(w, r, connect.CodeResourceExhausted, "Too many files")
			return
		}
		disposition := part.Header.Get("Content-Disposition")
		// multipart.Part.FileName applies filepath.Base, losing SDK absolute paths.
		_, params, e := mimeDisposition(disposition)
		name := params["filename"]
		if e != nil || part.FormName() != "file" || name == "" {
			part.Close()
			s.fail(w, r, connect.CodeInvalidArgument, "Invalid file part")
			return
		}
		if q := r.URL.Query().Get("path"); q != "" {
			if count > 1 {
				part.Close()
				s.fail(w, r, connect.CodeInvalidArgument, "Single path upload accepts one file")
				return
			}
			name = q
		}
		path, err := s.path(name)
		if err != nil {
			part.Close()
			s.fail(w, r, connect.CodeInvalidArgument, "Invalid path")
			return
		}
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			part.Close()
			s.fail(w, r, connect.CodeOf(fileError(err)), "Parent directory unavailable")
			return
		}
		tmp, err := os.CreateTemp(filepath.Dir(path), ".agentrally-upload-")
		if err != nil {
			part.Close()
			s.fail(w, r, connect.CodeOf(fileError(err)), "Cannot write file")
			return
		}
		n, err := io.Copy(tmp, io.LimitReader(part, s.cfg.Limits.MaxFileBytes+1))
		closeErr := tmp.Close()
		part.Close()
		if err != nil || closeErr != nil || n > s.cfg.Limits.MaxFileBytes {
			_ = os.Remove(tmp.Name())
			s.fail(w, r, connect.CodeResourceExhausted, "Upload failed or exceeds limit")
			return
		}
		if err = os.Rename(tmp.Name(), path); err != nil {
			_ = os.Remove(tmp.Name())
			s.fail(w, r, connect.CodeOf(fileError(err)), "Cannot complete file")
			return
		}
		out = append(out, uploaded{path, filepath.Base(path), "file"})
	}
	if count == 0 {
		s.fail(w, r, connect.CodeInvalidArgument, "File part required")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

var mimeDisposition = mime.ParseMediaType
