// Example: customer-configurable egress — the OpenVPN variant.
//
// Demonstrates:
//  1. Read the customer's .ovpn file from disk.
//  2. Save it to the reusable proxy library.
//  3. Start a session through it (set ProxyID on create).
//
// The API adds a missing `client` line by itself. It refuses a file without
// a `remote` line that names the server, and a file made for a VPN server,
// with a 400 — surfacing as BadRequestError in the SDK. A server address
// that is not public surfaces as ValidationError. Two refusals are not about
// the file: no machine takes a VPN right now (409, ConflictError, code
// `vpn_egress_not_available_yet`), and your list of proxies is full (400,
// BadRequestError, code `proxy_limit_reached`).
//
// The saved proxy stays in your list until you delete it, so each run adds one.
//
// Run with:
//
//     DRIFTSTACK_API_KEY=ds_live_... \
//       DRIFTSTACK_OVPN_CONFIG_PATH=/path/to/my.ovpn \
//       go run ./examples/egress_openvpn

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	driftstack "github.com/driftstackdev/driftstack-go"
)

const maxOvpnBytes = 256 * 1024

func main() {
	apiKey := os.Getenv("DRIFTSTACK_API_KEY")
	ovpnPath := os.Getenv("DRIFTSTACK_OVPN_CONFIG_PATH")
	if apiKey == "" || ovpnPath == "" {
		log.Fatal("DRIFTSTACK_API_KEY + DRIFTSTACK_OVPN_CONFIG_PATH required")
	}

	blob, err := os.ReadFile(ovpnPath)
	if err != nil {
		log.Fatalf("read %s: %v", ovpnPath, err)
	}
	if len(blob) > maxOvpnBytes {
		log.Fatalf("OpenVPN config %s is %d bytes; max %d", ovpnPath, len(blob), maxOvpnBytes)
	}

	client := driftstack.New(apiKey)
	ctx := context.Background()

	openvpn := map[string]any{"config_blob": string(blob)}
	if u := os.Getenv("DRIFTSTACK_OVPN_USERNAME"); u != "" {
		openvpn["username"] = u
	}
	if p := os.Getenv("DRIFTSTACK_OVPN_PASSWORD"); p != "" {
		openvpn["password"] = p
	}

	label := "openvpn-" + strings.TrimSuffix(filepath.Base(ovpnPath), filepath.Ext(ovpnPath))

	// The live account-proxies API stores the VPN endpoint as host:port, parsed
	// from the `remote <host> <port>` directive (defaults to 1194).
	ovpnHost, ovpnPort := "vpn.example.com", 1194
	if m := regexp.MustCompile(`(?m)^[ \t]*remote[ \t]+(\S+)(?:[ \t]+(\d+))?`).FindStringSubmatch(string(blob)); m != nil {
		ovpnHost = m[1]
		if m[2] != "" {
			if p, perr := strconv.Atoi(m[2]); perr == nil {
				ovpnPort = p
			}
		}
	}

	// 1. Save the OpenVPN config to the customer's reusable library (the live
	// account-proxies API). The .ovpn config_blob is write-only.
	saved, err := client.Egress.CreateProxy(ctx, &driftstack.AccountProxyInput{
		Label:   label,
		Scheme:  "openvpn",
		Host:    ovpnHost,
		Port:    ovpnPort,
		OpenVPN: openvpn,
	})
	if err != nil {
		var badRequest *driftstack.BadRequestError
		var validation *driftstack.ValidationError
		var conflict *driftstack.ConflictError
		var unavailable *driftstack.FeatureUnavailableError
		switch {
		case errors.As(err, &badRequest) && badRequest.Problem["code"] == "proxy_limit_reached",
			errors.As(err, &conflict) && conflict.Problem["code"] == "vpn_egress_not_available_yet",
			errors.As(err, &unavailable):
			// Refused for a reason that is not in the file: the server's sentence says what to do.
			fmt.Fprintf(os.Stderr, "OpenVPN proxy not saved: %v\nYour file is not the reason.\n", err)
			os.Exit(2)
		case errors.As(err, &badRequest), errors.As(err, &validation):
			fmt.Fprintf(os.Stderr,
				"OpenVPN proxy refused: %v\n"+
					"Check that it is the client file of your VPN, with a `remote` line that names the server.\n",
				err)
			os.Exit(3)
		default:
			log.Fatalf("CreateProxy: %v", err)
		}
	}
	fmt.Printf("Saved OpenVPN config id=%s label=%s scheme=%s\n", saved.ID, saved.Label, saved.Scheme)

	// 2. Start a session through the saved proxy.
	agent, err := client.AgentSessions.Create(ctx, &driftstack.CreateAgentSessionRequest{
		Mode:    "ai",
		ProxyID: saved.ID,
	}, &driftstack.CreateOptions{IdempotencyKey: newKey()})
	if err != nil {
		log.Fatalf("AgentSessions.Create: %v", err)
	}
	fmt.Printf("Created agent session %s through proxy %s\n", agent.ID, saved.ID)

	// End it: a session holds a slot and uses session time until closed.
	if err := client.AgentSessions.Close(ctx, agent.ID); err != nil {
		log.Fatalf("AgentSessions.Close: %v", err)
	}
}

// newKey returns a random idempotency key.
func newKey() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
