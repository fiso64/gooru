package gooru

import "gooru.local/types"

// EmbeddingJob prepares the library for smart search.
var EmbeddingJob = BackgroundJob{Kind: "media.embed", ResourceClass: "smart-search", Subject: "embeddings"}

func (c *Client) ListPendingEmbeddings(model string, limit int) ([]types.FileInfo, error) {
	return c.store.ListPendingEmbeddings(model, limit)
}

func (c *Client) CountEmbeddings(model string) (total, done int, err error) {
	return c.store.CountEmbeddings(model)
}

func (c *Client) PutEmbedding(hash, model string, vector []byte) error {
	return c.store.PutEmbedding(hash, model, vector)
}

func (c *Client) ForgetUnreadableEmbeddings() error { return c.store.ForgetUnreadableEmbeddings() }

func (c *Client) DeleteEmbeddings() error { return c.store.DeleteEmbeddings() }

func (c *Client) ReadEmbeddings(model string, after int64, add func(id int64, hash string, vector []byte)) error {
	return c.store.ReadEmbeddings(model, after, add)
}
