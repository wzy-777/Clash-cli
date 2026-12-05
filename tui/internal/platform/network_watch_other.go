//go:build !linux

package platform

import "context"

func watchNetwork(ctx context.Context, events chan struct{}) {
	pollInterfaces(ctx, events)
}
