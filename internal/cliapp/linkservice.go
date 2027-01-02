package cliapp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/dada-tuda/ddc/internal/auth"
)

// linkState is what a background link needs to reconnect on its own, without a
// sign-in that could expire: the address, the key and where to forward.
type linkState struct {
	URL   string `json:"url"`
	Key   string `json:"key"`
	Local string `json:"local"`
}

// linkName matches what the console accepts; it also keeps a name from walking
// out of the directories the files below are written into.
var linkName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,28}[a-z0-9])?$`)

func linkStatePath(name string) (string, error) {
	if !linkName.MatchString(name) {
		return "", fmt.Errorf("имя %q: только строчные латинские буквы, цифры и дефис, до 30 знаков", name)
	}
	dir, err := auth.ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "links", name+".json"), nil
}

// RunLinkService is what the installed service executes.
func RunLinkService(ctx context.Context, name string, out io.Writer) error {
	path, err := linkStatePath(name)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var s linkState
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return runTunnel(ctx, s, out)
}

// service is the per-user unit of one link on this system.
type service struct {
	path    string
	content string
	start   [][]string
	stop    [][]string
}

func linkService(goos, home, executable, name string) (service, error) {
	switch goos {
	case "linux":
		unit := "ddc-link-" + name + ".service"
		return service{
			path: filepath.Join(home, ".config", "systemd", "user", unit),
			content: "[Unit]\nDescription=Dada Cloud link " + name + "\nAfter=network-online.target\n\n" +
				"[Service]\nExecStart=\"" + executable + "\" link run " + name + "\nRestart=always\nRestartSec=10\n\n" +
				"[Install]\nWantedBy=default.target\n",
			start: [][]string{{"systemctl", "--user", "daemon-reload"}, {"systemctl", "--user", "enable", unit}, {"systemctl", "--user", "restart", unit}},
			stop:  [][]string{{"systemctl", "--user", "disable", "--now", unit}},
		}, nil
	case "darwin":
		label := "ru.dada-tuda.ddc-link." + name
		path := filepath.Join(home, "Library", "LaunchAgents", label+".plist")
		escaped := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(executable)
		return service{
			path: path,
			content: `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>` + label + `</string>
<key>ProgramArguments</key><array><string>` + escaped + `</string><string>link</string><string>run</string><string>` + name + `</string></array>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><true/>
</dict></plist>
`,
			start: [][]string{{"launchctl", "load", "-w", path}},
			stop:  [][]string{{"launchctl", "unload", "-w", path}},
		}, nil
	}
	return service{}, fmt.Errorf("--service пока есть только для Linux и macOS")
}

var runCommand = func(argv []string) error {
	output, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %v %s", strings.Join(argv, " "), err, strings.TrimSpace(string(output)))
	}
	return nil
}

func currentLinkService(name string) (service, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return service{}, err
	}
	executable, err := os.Executable()
	if err != nil {
		return service{}, err
	}
	return linkService(runtime.GOOS, home, executable, name)
}

func installLinkService(name string, s linkState, out io.Writer) error {
	statePath, err := linkStatePath(name)
	if err != nil {
		return err
	}
	svc, err := currentLinkService(name)
	if err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	for _, f := range []struct {
		path string
		data []byte
	}{{statePath, data}, {svc.path, []byte(svc.content)}} {
		if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(f.path, f.data, 0o600); err != nil {
			return err
		}
	}
	if runtime.GOOS == "darwin" {
		_ = runCommand(svc.stop[0]) // a loaded agent does not reread its file
	}
	for _, argv := range svc.start {
		if err := runCommand(argv); err != nil {
			return err
		}
	}
	fmt.Fprintln(out, "Ссылка работает в фоне. Убрать: ddc link rm "+name)
	if runtime.GOOS == "linux" {
		// Without lingering a user service waits for the user to sign in.
		if err := runCommand([]string{"loginctl", "enable-linger"}); err != nil {
			fmt.Fprintln(out, "Чтобы ссылка поднималась после перезагрузки без входа в систему, выполните: sudo loginctl enable-linger $USER")
		}
	}
	return nil
}

// removeLinkService undoes installLinkService; no service is not an error.
func removeLinkService(name string, out io.Writer) error {
	statePath, err := linkStatePath(name)
	if err != nil {
		return err
	}
	if _, err := os.Stat(statePath); os.IsNotExist(err) {
		return nil
	}
	svc, err := currentLinkService(name)
	if err != nil {
		return err
	}
	for _, argv := range svc.stop {
		if err := runCommand(argv); err != nil {
			fmt.Fprintln(out, err)
		}
	}
	for _, path := range []string{svc.path, statePath} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
