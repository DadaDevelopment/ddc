package apiclient

import (
	"context"
	"net/url"
)

// Link is a public address that leads to a program on the user's own computer.
type Link struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	LocalPort int    `json:"local_port"`
	Status    string `json:"status"`
}

// LinkCredentials are what the computer signs in to the gateway with.
type LinkCredentials struct {
	URL string `json:"url"`
	Key string `json:"key"`
}

func linksPath(projectID, envID string) string {
	return "/projects/" + url.PathEscape(projectID) + "/environments/" + url.PathEscape(envID) + "/links"
}

func (c *Client) ListLinks(ctx context.Context, projectID, envID string) ([]Link, error) {
	var out struct {
		Links []Link `json:"links"`
	}
	if err := c.doJSON(ctx, "GET", linksPath(projectID, envID), nil, "", &out); err != nil {
		return nil, err
	}
	return out.Links, nil
}

func (c *Client) CreateLink(ctx context.Context, projectID, envID, name string, port int) (Link, error) {
	body, err := jsonBody(map[string]any{"name": name, "local_port": port})
	if err != nil {
		return Link{}, err
	}
	var out Link
	err = c.doJSON(ctx, "POST", linksPath(projectID, envID), body, "application/json", &out)
	return out, err
}

func (c *Client) DeleteLink(ctx context.Context, projectID, envID, name string) error {
	return c.doJSON(ctx, "DELETE", linksPath(projectID, envID)+"/"+url.PathEscape(name), nil, "", nil)
}

func (c *Client) LinkCredentials(ctx context.Context, projectID, envID, name string) (LinkCredentials, error) {
	var out LinkCredentials
	err := c.doJSON(ctx, "POST", linksPath(projectID, envID)+"/"+url.PathEscape(name)+"/credentials", nil, "", &out)
	return out, err
}
