package platform

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"
)

const networkPollInterval = 2 * time.Second

func WatchNetwork(ctx context.Context) <-chan struct{} {
	events := make(chan struct{}, 1)
	go watchNetwork(ctx, events)
	return events
}

func notifyNetworkChange(events chan struct{}) {
	select {
	case events <- struct{}{}:
	default:
	}
}

func pollInterfaces(ctx context.Context, events chan struct{}) {
	previous := interfaceFingerprint()
	ticker := time.NewTicker(networkPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			current := interfaceFingerprint()
			if current != previous {
				previous = current
				notifyNetworkChange(events)
			}
		}
	}
}

func interfaceFingerprint() string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var builder strings.Builder
	for _, iface := range interfaces {
		fmt.Fprintf(&builder, "%d:%s:%s;", iface.Index, iface.Name, iface.Flags)
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			fmt.Fprintf(&builder, "%s;", address.String())
		}
	}
	return builder.String()
}
