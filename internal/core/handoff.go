package core

import (
	"github.com/mika-rafie/alamino/internal/handoff"
	"github.com/mika-rafie/alamino/internal/pack"
)

// Handoffs is the handoff engine of the app's home: the cards started with
// the packs the programs carry, and the helper commands their roles run.
func (c *Core) Handoffs() (*handoff.Engine, error) {
	packs, err := c.library()
	if err != nil {
		return nil, err
	}
	return handoff.New(c.db, c.home, packs, c.now), nil
}

// library is the packs a card goes down.
func (c *Core) library() (*pack.Library, error) {
	if c.packs != nil {
		return c.packs, nil
	}
	return pack.Builtin()
}
