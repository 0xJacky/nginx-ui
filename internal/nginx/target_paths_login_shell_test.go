package nginx

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"

	hostssh "github.com/0xJacky/Nginx-UI/internal/host/ssh"
	gossh "golang.org/x/crypto/ssh"
)

// loginShellSSHServer is an SSH server that runs every exec request the way
// sshd does: as `<login shell> -c <command line>`, with the channel as
// stdin and stdout. It records each command line it receives.
type loginShellSSHServer struct {
	addr     string
	hostKey  gossh.PublicKey
	mu       sync.Mutex
	commands []string
}

func (s *loginShellSSHServer) received() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.commands)
}

func startLoginShellSSHServer(t *testing.T, shell, dir string) *loginShellSSHServer {
	t.Helper()
	_, hostPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := gossh.NewSignerFromKey(hostPrivate)
	if err != nil {
		t.Fatal(err)
	}
	config := &gossh.ServerConfig{
		PublicKeyCallback: func(gossh.ConnMetadata, gossh.PublicKey) (*gossh.Permissions, error) {
			return nil, nil
		},
	}
	config.AddHostKey(hostSigner)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	server := &loginShellSSHServer{addr: listener.Addr().String(), hostKey: hostSigner.PublicKey()}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go server.serve(conn, config, shell, dir)
		}
	}()
	return server
}

func (s *loginShellSSHServer) serve(conn net.Conn, config *gossh.ServerConfig, shell, dir string) {
	sshConn, channels, requests, err := gossh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	defer sshConn.Close()
	go gossh.DiscardRequests(requests)
	for newChannel := range channels {
		if newChannel.ChannelType() != "session" {
			_ = newChannel.Reject(gossh.UnknownChannelType, "session only")
			continue
		}
		channel, channelRequests, err := newChannel.Accept()
		if err != nil {
			continue
		}
		go s.session(channel, channelRequests, shell, dir)
	}
}

func (s *loginShellSSHServer) session(channel gossh.Channel, requests <-chan *gossh.Request, shell, dir string) {
	defer channel.Close()
	for request := range requests {
		if request.Type != "exec" {
			if request.WantReply {
				_ = request.Reply(false, nil)
			}
			continue
		}
		var payload struct{ Command string }
		if err := gossh.Unmarshal(request.Payload, &payload); err != nil {
			_ = request.Reply(false, nil)
			return
		}
		_ = request.Reply(true, nil)
		s.mu.Lock()
		s.commands = append(s.commands, payload.Command)
		s.mu.Unlock()

		cmd := exec.Command(shell, "-c", payload.Command)
		cmd.Dir = dir
		cmd.Stdin = channel
		cmd.Stdout = channel
		cmd.Stderr = channel.Stderr()
		status := uint32(0)
		if err := cmd.Run(); err != nil {
			status = 1
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) && exitErr.ExitCode() > 0 {
				status = uint32(exitErr.ExitCode())
			}
		}
		_, _ = channel.SendRequest("exit-status", false, gossh.Marshal(struct{ Status uint32 }{status}))
		return
	}
}

// newLoginShellSSHRunner is the SSH runner of the mounted SSH mode,
// connected to server with a fresh client key and a known_hosts file that
// trusts the server's host key.
func newLoginShellSSHRunner(t *testing.T, server *loginShellSSHServer) *sshRunner {
	t.Helper()
	keys := t.TempDir()
	_, clientPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := gossh.MarshalPrivateKey(clientPrivate, "")
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(keys, "id_ed25519")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	knownHosts, err := hostssh.NewKnownHosts(filepath.Join(keys, "known_hosts"))
	if err != nil {
		t.Fatal(err)
	}
	if err := knownHosts.Trust(server.addr, server.hostKey); err != nil {
		t.Fatal(err)
	}
	client := hostssh.NewClient(hostssh.ClientOptions{
		Address:        server.addr,
		User:           "nginx-ui",
		PrivateKeyPath: keyPath,
		KnownHosts:     knownHosts,
		Config:         hostssh.Config{SudoPrefix: "sudo -n", NginxSbinPath: "/usr/sbin/nginx"},
	})
	t.Cleanup(func() { _ = client.Close() })
	return &sshRunner{client: client, goos: runtime.GOOS}
}

// sshd hands the command line to the user's login shell, and csh, tcsh and
// fish quote differently than POSIX sh. The target reports therefore send
// nothing but a constant on the command line: paths a configuration chose,
// such as `access_log "/tmp/x;touch /tmp/pwn;#";`, travel on stdin and never
// run, whichever login shell the SSH user has.
func TestTargetReportsOverSSHIgnoreTheLoginShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the target reports run on a POSIX shell")
	}
	for _, name := range []string{"sh", "bash", "zsh", "dash", "ksh", "csh", "tcsh", "fish"} {
		t.Run(name, func(t *testing.T) {
			shell, err := exec.LookPath(name)
			if err != nil {
				t.Skipf("%s is not installed", name)
			}
			base := targetPathsTestBase(t)
			// Commands smuggled into a path would create the marker, by
			// absolute path or in the session's working directory.
			marker := filepath.Join(base, "pwned")
			work := filepath.Join(base, "work")
			if err := os.Mkdir(work, 0o755); err != nil {
				t.Fatal(err)
			}
			existing := filepath.Join(base, `q'uote"d;touch pwned;#\`)
			if err := os.Mkdir(existing, 0o755); err != nil {
				t.Fatal(err)
			}

			paths := []string{
				// csh and tcsh: the multi-line script ran line by line and
				// the quoting inverted.
				base + "/x;touch " + marker + ";#",
				// fish: \' inside single quotes is an escaped quote.
				base + `/a\`,
				base + "/b;touch " + marker + " #",
				base + "/$(touch " + marker + ")",
				base + "/`touch " + marker + "`",
				base + "/!touch " + marker,
				base + `/a'b"c`,
				existing,
				filepath.Join(existing, "access.log"),
			}

			server := startLoginShellSSHServer(t, shell, work)
			runner := newLoginShellSSHRunner(t, server)
			resolved, err := ResolveTargetPathsVia(runner.RunScript, paths)
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range paths {
				if got, ok := resolved[path]; !ok || got.Path != path || got.LeafHidden {
					t.Errorf("%q resolves to %+v (present %v)", path, got, ok)
				}
			}

			modules := filepath.Join(existing, "modules")
			if err := os.Mkdir(modules, 0o755); err != nil {
				t.Fatal(err)
			}
			inspection, err := InspectModulesDirVia(runner.RunScript, modules, paths)
			if err != nil {
				t.Fatal(err)
			}
			if inspection.Dir != modules {
				t.Errorf("modules directory = %q, want %q", inspection.Dir, modules)
			}

			for _, dir := range []string{base, work} {
				if _, err := os.Lstat(filepath.Join(dir, "pwned")); err == nil {
					t.Fatalf("a path ran as a command under %s", name)
				}
			}
			for _, command := range server.received() {
				if command != "/bin/sh -s" {
					t.Fatalf("SSH command line %q carries more than the constant", command)
				}
			}
			if len(server.received()) != 2 {
				t.Fatalf("SSH commands = %q, want the two reports", server.received())
			}
		})
	}
}

// The SSH runner's script command needs no quoting and no sudo, so the
// login shell receives exactly the constant.
func TestSSHScriptCommandIsAConstantWord(t *testing.T) {
	for _, word := range sshScriptCommand {
		if hostssh.ShellQuote(word) != word {
			t.Fatalf("%q would be quoted", word)
		}
	}
}
