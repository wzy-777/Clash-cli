package platform

import (
	"context"
	"unsafe"

	"golang.org/x/sys/unix"
)

const networkPollTimeoutMs = 500

func watchNetwork(ctx context.Context, events chan struct{}) {
	if !watchNetlink(ctx, events) {
		pollInterfaces(ctx, events)
	}
}

func watchNetlink(ctx context.Context, events chan struct{}) bool {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.NETLINK_ROUTE)
	if err != nil {
		return false
	}
	defer unix.Close(fd)
	address := &unix.SockaddrNetlink{
		Family: unix.AF_NETLINK,
		Groups: unix.RTMGRP_LINK | unix.RTMGRP_IPV4_IFADDR | unix.RTMGRP_IPV6_IFADDR,
	}
	if err := unix.Bind(fd, address); err != nil {
		return false
	}
	if err := unix.SetNonblock(fd, true); err != nil {
		return false
	}
	buffer := make([]byte, 8192)
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for {
		if ctx.Err() != nil {
			return true
		}
		ready, err := unix.Poll(fds, networkPollTimeoutMs)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return true
		}
		if ready == 0 {
			continue
		}
		for {
			size, _, err := unix.Recvfrom(fd, buffer, 0)
			if err == unix.EAGAIN || err == unix.EWOULDBLOCK {
				break
			}
			if err == unix.ENOBUFS {
				notifyNetworkChange(events)
				break
			}
			if err != nil {
				return true
			}
			if networkMessage(buffer[:size]) {
				notifyNetworkChange(events)
			}
		}
	}
}

func networkMessage(data []byte) bool {
	for len(data) >= unix.NLMSG_HDRLEN {
		header := (*unix.NlMsghdr)(unsafe.Pointer(&data[0]))
		length := int(header.Len)
		if length < unix.NLMSG_HDRLEN || length > len(data) {
			return false
		}
		switch header.Type {
		case unix.RTM_NEWLINK, unix.RTM_DELLINK, unix.RTM_NEWADDR, unix.RTM_DELADDR:
			return true
		}
		aligned := (length + 3) &^ 3
		if aligned > len(data) {
			return false
		}
		data = data[aligned:]
	}
	return false
}
