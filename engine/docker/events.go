package docker

import (
	"context"
	"time"

	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"
)

type Event struct {
	Action      string
	ContainerID string
	Name        string
	ExitCode    string
	ServiceID   string
}

func (c *Client) Watch(ctx context.Context, fn func(Event)) {
	filters := make(client.Filters).Add("type", string(events.ContainerEventType)).Add("event", "die", "oom")
	for {
		if ctx.Err() != nil {
			return
		}
		res := c.cli.Events(ctx, client.EventsListOptions{Filters: filters})
	loop:
		for {
			select {
			case <-ctx.Done():
				return
			case err, ok := <-res.Err:
				if ctx.Err() != nil {
					return
				}
				if !ok || err != nil {
					time.Sleep(3 * time.Second)
				}
				break loop
			case msg, ok := <-res.Messages:
				if !ok {
					time.Sleep(3 * time.Second)
					break loop
				}
				if msg.Action == events.ActionDie && c.isIntentional(msg.Actor.ID) {
					continue
				}
				if fn != nil {
					fn(Event{
						Action:      string(msg.Action),
						ContainerID: msg.Actor.ID,
						Name:        msg.Actor.Attributes["name"],
						ExitCode:    msg.Actor.Attributes["exitCode"],
						ServiceID:   msg.Actor.Attributes["lightr.service_id"],
					})
				}
			}
		}
	}
}
