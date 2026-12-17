// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package providers

import (
	"context"
	"net"
)

type httptestDialer struct {
	addr string
}

func (d *httptestDialer) DialContext(ctx context.Context, network, _ string) (net.Conn, error) {
	var nd net.Dialer
	return nd.DialContext(ctx, network, d.addr)
}
