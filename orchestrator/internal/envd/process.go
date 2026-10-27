package envd

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	pb "agentrally/orchestrator/internal/envdpb/process"
	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
)

type eventRecord struct {
	offset int64
	length int
}
type process struct {
	server   *Server
	cmd      *exec.Cmd
	info     *pb.ProcessInfo
	stdin    io.WriteCloser
	inputMu  sync.Mutex
	mu       sync.Mutex
	spool    *os.File
	events   []eventRecord
	offset   int64
	output   int64
	notify   chan struct{}
	done     bool
	finished time.Time
	failure  error
}

func (p *process) kill() {
	if p.cmd.Process != nil {
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	}
}
func (p *process) append(event *pb.ProcessEvent) error {
	data, err := proto.Marshal(event)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	n, err := p.spool.WriteAt(data, p.offset)
	if err != nil || n != len(data) {
		p.failure = connect.NewError(connect.CodeResourceExhausted, errors.New("Output spool unavailable"))
		p.kill()
		close(p.notify)
		p.notify = make(chan struct{})
		return p.failure
	}
	p.events = append(p.events, eventRecord{p.offset, n})
	p.offset += int64(n)
	close(p.notify)
	p.notify = make(chan struct{})
	return nil
}

type outputWriter struct {
	p      *process
	stderr bool
}

func (w outputWriter) Write(b []byte) (int, error) {
	p := w.p
	s := p.server
	for offset := 0; offset < len(b); {
		end := min(offset+32*1024, len(b))
		chunk := b[offset:end]
		s.mu.Lock()
		p.mu.Lock()
		over := p.output+int64(len(chunk)) > s.cfg.Limits.MaxProcessOutputBytes || s.retained+int64(len(chunk)) > s.cfg.Limits.MaxRetainedOutputBytes
		if !over {
			p.output += int64(len(chunk))
			s.retained += int64(len(chunk))
		} else {
			p.failure = connect.NewError(connect.CodeResourceExhausted, errors.New("Process output limit exceeded"))
		}
		p.mu.Unlock()
		s.mu.Unlock()
		if over {
			p.kill()
			return offset, errors.New("output limit exceeded")
		}
		event := &pb.ProcessEvent_DataEvent{}
		if w.stderr {
			event.Output = &pb.ProcessEvent_DataEvent_Stderr{Stderr: chunk}
		} else {
			event.Output = &pb.ProcessEvent_DataEvent_Stdout{Stdout: chunk}
		}
		if err := p.append(&pb.ProcessEvent{Event: &pb.ProcessEvent_Data{Data: event}}); err != nil {
			return offset, err
		}
		offset = end
	}
	return len(b), nil
}
func (s *Server) start(in *pb.StartRequest) (*process, error) {
	if in.Pty != nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("PTY is not supported"))
	}
	if in.Process == nil || in.Process.Cmd == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Process command is required"))
	}
	for k := range in.Process.Envs {
		if (strings.HasPrefix(k, "AGENTRALLY_") || strings.HasPrefix(k, "ARALLY_")) || strings.ContainsAny(k, "=\x00") || k == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Invalid environment name"))
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("Execution expired"))
	}
	active := 0
	for _, p := range s.processes {
		p.mu.Lock()
		done := p.done
		p.mu.Unlock()
		if !done {
			active++
		}
		if in.Tag != nil && p.info.Tag != nil && *in.Tag == *p.info.Tag && !done {
			return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("Process tag is in use"))
		}
	}
	if active >= s.cfg.Limits.MaxProcesses {
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("Process limit exceeded"))
	}
	cmd := exec.Command(in.Process.Cmd, in.Process.Args...)
	cmd.Dir = s.cfg.Home
	if in.Process.Cwd != nil {
		var err error
		cmd.Dir, err = s.path(*in.Process.Cwd)
		if err != nil {
			return nil, err
		}
	}
	env := map[string]string{}
	for _, v := range s.cfg.Env {
		if k, v, ok := strings.Cut(v, "="); ok {
			env[k] = v
		}
	}
	for k, v := range in.Process.Envs {
		env[k] = v
	}
	env["HOME"] = s.cfg.Home
	if _, ok := env["PATH"]; !ok {
		env["PATH"] = "/usr/local/bin:/usr/bin:/bin"
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	f, err := os.CreateTemp(s.spool, "output-")
	if err != nil {
		return nil, fileError(err)
	}
	p := &process{server: s, cmd: cmd, spool: f, notify: make(chan struct{})}
	cmd.Stdout = outputWriter{p: p}
	cmd.Stderr = outputWriter{p: p, stderr: true}
	if in.Stdin == nil || *in.Stdin {
		p.stdin, err = cmd.StdinPipe()
		if err != nil {
			f.Close()
			os.Remove(f.Name())
			return nil, err
		}
	}
	if err = cmd.Start(); err != nil {
		f.Close()
		os.Remove(f.Name())
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Cannot start process"))
	}
	pid := uint32(cmd.Process.Pid)
	p.info = &pb.ProcessInfo{Config: proto.Clone(in.Process).(*pb.ProcessConfig), Pid: pid, Tag: in.Tag}
	s.processes[pid] = p
	_ = p.append(&pb.ProcessEvent{Event: &pb.ProcessEvent_Start{Start: &pb.ProcessEvent_StartEvent{Pid: pid}}})
	timer := time.AfterFunc(time.Duration(s.cfg.Limits.MaxProcessSeconds)*time.Second, func() {
		p.mu.Lock()
		if !p.done {
			p.failure = connect.NewError(connect.CodeDeadlineExceeded, errors.New("Process lifetime exceeded"))
			p.kill()
		}
		p.mu.Unlock()
	})
	go func() {
		err := cmd.Wait()
		// A process handle owns its entire group, including children that have
		// detached their output pipes. They must not outlive the completed handle.
		p.kill()
		timer.Stop()
		p.inputMu.Lock()
		if p.stdin != nil {
			_ = p.stdin.Close()
		}
		p.inputMu.Unlock()
		exit := int32(0)
		if err != nil {
			exit = int32(cmd.ProcessState.ExitCode())
			if exit < 0 {
				exit = 128 + int32(cmd.ProcessState.Sys().(syscall.WaitStatus).Signal())
			}
		}
		_ = p.append(&pb.ProcessEvent{Event: &pb.ProcessEvent_End{End: &pb.ProcessEvent_EndEvent{ExitCode: exit, Exited: true, Status: "exited"}}})
		p.mu.Lock()
		p.done = true
		p.finished = time.Now()
		close(p.notify)
		p.notify = make(chan struct{})
		p.mu.Unlock()
		time.AfterFunc(60*time.Second, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			p.mu.Lock()
			defer p.mu.Unlock()
			delete(s.processes, pid)
			s.retained -= p.output
			_ = p.spool.Close()
			_ = os.Remove(p.spool.Name())
		})
	}()
	return p, nil
}
func (s *Server) find(sel *pb.ProcessSelector) (*process, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sel != nil {
		for pid, p := range s.processes {
			if pid == sel.GetPid() || (sel.GetTag() != "" && p.info.GetTag() == sel.GetTag()) {
				return p, nil
			}
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New("Process not found"))
}
func (s *Server) attach(ctx context.Context, p *process, send func(*pb.ProcessEvent) error) error {

	ctx, cancel := context.WithTimeout(ctx, time.Duration(s.cfg.Limits.MaxProcessSeconds)*time.Second)
	defer cancel()
	keep := time.NewTicker(10 * time.Second)
	defer keep.Stop()
	index := 0
	for {
		p.mu.Lock()
		if index < len(p.events) {
			rec := p.events[index]
			data := make([]byte, rec.length)
			_, err := p.spool.ReadAt(data, rec.offset)
			p.mu.Unlock()
			if err != nil {
				return connect.NewError(connect.CodeUnavailable, errors.New("Output no longer retained"))
			}
			event := &pb.ProcessEvent{}
			if err = proto.Unmarshal(data, event); err != nil {
				return err
			}
			if event.GetEnd() != nil {
				p.mu.Lock()
				failure := p.failure
				p.mu.Unlock()
				if failure != nil {
					return failure
				}
			}
			if err = send(event); err != nil {
				return err
			}
			index++
			continue
		}
		done, failure, notify := p.done, p.failure, p.notify
		p.mu.Unlock()
		if done {
			return failure
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.ctx.Done():
			return connect.NewError(connect.CodeNotFound, errors.New("Execution expired"))
		case <-notify:
		case <-keep.C:
			if err := send(&pb.ProcessEvent{Event: &pb.ProcessEvent_Keepalive{Keepalive: &pb.ProcessEvent_KeepAlive{}}}); err != nil {
				return err
			}
		}
	}
}
func (s *Server) Start(ctx context.Context, r *connect.Request[pb.StartRequest], stream *connect.ServerStream[pb.StartResponse]) error {
	release, err := s.streamSlot()
	if err != nil {
		return err
	}
	defer release()
	p, err := s.start(r.Msg)
	if err != nil {
		return err
	}
	return s.attach(ctx, p, func(e *pb.ProcessEvent) error { return stream.Send(&pb.StartResponse{Event: e}) })
}
func (s *Server) Connect(ctx context.Context, r *connect.Request[pb.ConnectRequest], stream *connect.ServerStream[pb.ConnectResponse]) error {
	release, err := s.streamSlot()
	if err != nil {
		return err
	}
	defer release()
	p, err := s.find(r.Msg.Process)
	if err != nil {
		return err
	}
	return s.attach(ctx, p, func(e *pb.ProcessEvent) error { return stream.Send(&pb.ConnectResponse{Event: e}) })
}
func (s *Server) List(ctx context.Context, r *connect.Request[pb.ListRequest]) (*connect.Response[pb.ListResponse], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := &pb.ListResponse{Processes: []*pb.ProcessInfo{}}
	for _, p := range s.processes {
		p.mu.Lock()
		done := p.done
		p.mu.Unlock()
		if !done {
			out.Processes = append(out.Processes, proto.Clone(p.info).(*pb.ProcessInfo))
		}
	}
	sort.Slice(out.Processes, func(i, j int) bool { return out.Processes[i].Pid < out.Processes[j].Pid })
	return connect.NewResponse(out), nil
}
func (s *Server) SendSignal(ctx context.Context, r *connect.Request[pb.SendSignalRequest]) (*connect.Response[pb.SendSignalResponse], error) {
	if r.Msg.Signal != pb.Signal_SIGNAL_SIGTERM && r.Msg.Signal != pb.Signal_SIGNAL_SIGKILL {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Unsupported signal"))
	}
	p, err := s.find(r.Msg.Process)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.done {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("Process exited"))
	}
	if err = syscall.Kill(-p.cmd.Process.Pid, syscall.Signal(r.Msg.Signal)); err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("Process exited"))
	}
	return connect.NewResponse(&pb.SendSignalResponse{}), nil
}
func (s *Server) SendInput(ctx context.Context, r *connect.Request[pb.SendInputRequest]) (*connect.Response[pb.SendInputResponse], error) {
	if r.Msg.Input == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Input required"))
	}
	if _, ok := r.Msg.Input.Input.(*pb.ProcessInput_Stdin); !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("PTY input is unsupported"))
	}
	p, err := s.find(r.Msg.Process)
	if err != nil {
		return nil, err
	}
	p.inputMu.Lock()
	defer p.inputMu.Unlock()
	if p.stdin == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("stdin closed"))
	}
	if _, err = p.stdin.Write(r.Msg.Input.GetStdin()); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("stdin unavailable"))
	}
	return connect.NewResponse(&pb.SendInputResponse{}), nil
}
func (s *Server) CloseStdin(ctx context.Context, r *connect.Request[pb.CloseStdinRequest]) (*connect.Response[pb.CloseStdinResponse], error) {
	p, err := s.find(r.Msg.Process)
	if err != nil {
		return nil, err
	}
	p.inputMu.Lock()
	defer p.inputMu.Unlock()
	if p.stdin != nil {
		_ = p.stdin.Close()
		p.stdin = nil
	}
	return connect.NewResponse(&pb.CloseStdinResponse{}), nil
}

func (s *Server) streamSlot() (func(), error) {
	select {
	case s.streams <- struct{}{}:
		return func() { <-s.streams }, nil
	default:
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("Stream limit exceeded"))
	}
}
