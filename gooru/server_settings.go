package gooru

// UpdateServerSettings stores and removes settings changed in the web
// interface. Values are JSON; their meaning belongs to the server.
func (c *Client) UpdateServerSettings(set map[string]string, unset []string) error {
	return c.store.UpdateServerSettings(set, unset)
}
