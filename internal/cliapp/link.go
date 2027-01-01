package cliapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/dada-tuda/ddc/internal/agentmarker"
	"github.com/dada-tuda/ddc/internal/apiclient"
	"github.com/dada-tuda/ddc/internal/link"
)

// LinkOptions are the resolved inputs of one `ddc link` run.
type LinkOptions struct {
	Action  string // "connect", "list" or "rm"
	Name    string
	Target  string // port, or host:port of the program
	Project string
	Service bool // start with the computer instead of running here
}

// localAddress turns "2283" or "192.168.1.5:2283" into a dialable address.
func localAddress(target string) (string, int, error) {
	host, portText := "127.0.0.1", target
	if strings.Contains(target, ":") {
		var err error
		if host, portText, err = net.SplitHostPort(target); err != nil {
			return "", 0, fmt.Errorf("адрес %q: %w", target, err)
		}
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, fmt.Errorf("%q не похоже на порт", portText)
	}
	return net.JoinHostPort(host, portText), port, nil
}

// linkPlace is a link found in one of the user's environments.
type linkPlace struct {
	project apiclient.Project
	envID   string
	link    apiclient.Link
}

// findLinks walks the user's projects (or the one named) and returns every
// link in them together with the environment a new link would go into.
func findLinks(ctx context.Context, client *apiclient.Client, project string) ([]linkPlace, []linkPlace, error) {
	projects, err := client.ListProjects(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("список проектов: %s", apiclient.Explain(err))
	}
	if project != "" {
		p, ok := findProject(projects, project)
		if !ok {
			return nil, nil, fmt.Errorf("проекта %q нет", project)
		}
		projects = []apiclient.Project{p}
	}
	var links, places []linkPlace
	for _, p := range projects {
		envs, err := client.GetProjectEnvironments(ctx, p.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("список окружений: %s", apiclient.Explain(err))
		}
		for i, e := range envs {
			found, err := client.ListLinks(ctx, p.ID, e.ID)
			var apiErr *apiclient.APIError
			if errors.As(err, &apiErr) && (apiErr.Status == http.StatusForbidden || apiErr.Status == http.StatusNotFound) {
				continue // a project the user may only read
			}
			if err != nil {
				return nil, nil, fmt.Errorf("список ссылок: %s", apiclient.Explain(err))
			}
			for _, l := range found {
				links = append(links, linkPlace{project: p, envID: e.ID, link: l})
			}
			if e.Name == "prod" || len(envs) == 1 || (i == 0 && len(places) == 0) {
				places = append(places, linkPlace{project: p, envID: e.ID})
			}
		}
	}
	return links, places, nil
}

func named(links []linkPlace, name string) (linkPlace, error) {
	var hits []linkPlace
	for _, l := range links {
		if l.link.Name == name {
			hits = append(hits, l)
		}
	}
	switch len(hits) {
	case 0:
		return linkPlace{}, nil
	case 1:
		return hits[0], nil
	}
	return linkPlace{}, fmt.Errorf("ссылка %q есть в нескольких проектах - добавьте --project", name)
}

// Link creates, connects, lists and removes links.
func Link(ctx context.Context, cfg Config, opts LinkOptions, out io.Writer) error {
	var local string
	var port int
	if opts.Action == "connect" {
		var err error
		if local, port, err = localAddress(opts.Target); err != nil {
			return err
		}
	}
	if err := EnsureLoggedIn(ctx, cfg, out); err != nil {
		return err
	}
	client := apiclient.New(cfg.APIBase, &http.Client{}, TokenSource(cfg), agentmarker.DetectFromEnv())
	links, places, err := findLinks(ctx, client, opts.Project)
	if err != nil {
		return err
	}

	if opts.Action == "list" {
		if len(links) == 0 {
			fmt.Fprintln(out, "Ссылок пока нет. Создать: ddc link <порт> --name <имя>")
		}
		for _, l := range links {
			fmt.Fprintf(out, "%-20s %-8s %s  (проект %s)\n", l.link.Name, l.link.Status, l.link.URL, l.project.Name)
		}
		return nil
	}

	place, err := named(links, opts.Name)
	if err != nil {
		return err
	}
	if opts.Action == "rm" {
		// The service goes first: it is on this computer whatever the console says.
		if err := removeLinkService(opts.Name, out); err != nil {
			return err
		}
		if place.envID == "" {
			return fmt.Errorf("ссылки %q нет", opts.Name)
		}
		if err := client.DeleteLink(ctx, place.project.ID, place.envID, opts.Name); err != nil {
			return fmt.Errorf("удаление ссылки: %s", apiclient.Explain(err))
		}
		fmt.Fprintf(out, "Ссылка %s удалена, адрес больше не открывается.\n", opts.Name)
		return nil
	}

	if place.envID == "" {
		if len(places) != 1 {
			return fmt.Errorf("в каком проекте создать ссылку? Добавьте --project <имя>")
		}
		place = places[0]
		created, err := client.CreateLink(ctx, place.project.ID, place.envID, opts.Name, port)
		if err != nil {
			return fmt.Errorf("создание ссылки: %s", apiclient.Explain(err))
		}
		place.link = created
	}
	if place.link.Status == "disabled" {
		return fmt.Errorf("ссылка %q выключена", opts.Name)
	}
	creds, err := client.LinkCredentials(ctx, place.project.ID, place.envID, opts.Name)
	if err != nil {
		return fmt.Errorf("ключ ссылки: %s", apiclient.Explain(err))
	}
	saved := linkState{URL: creds.URL, Key: creds.Key, Local: local}
	fmt.Fprintf(out, "%s -> %s\nПо этому адресу программу увидит любой в интернете: её защищает только её собственный вход.\n", creds.URL, local)
	if opts.Service {
		return installLinkService(opts.Name, saved, out)
	}
	fmt.Fprintln(out, "Пока команда работает, ссылка открывается. Остановить: Ctrl+C. Чтобы работала и после перезагрузки: добавьте --service")
	return runTunnel(ctx, saved, out)
}

func runTunnel(ctx context.Context, s linkState, out io.Writer) error {
	err := link.Tunnel{URL: s.URL, Key: s.Key, Local: s.Local, Up: func() {
		fmt.Fprintln(out, "Подключено: "+s.URL)
	}}.Run(ctx)
	if errors.Is(err, link.ErrRejected) {
		return fmt.Errorf("ссылка удалена, выключена или ей сменили ключ - запустите ddc link заново")
	}
	return err
}
