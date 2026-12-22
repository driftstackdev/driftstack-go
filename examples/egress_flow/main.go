// Example: saved-proxy flow. Save a SOCKS5 proxy, bind it to a profile, and
// delete it only once no profile uses it.
//
//  1. Save a reusable SOCKS5 proxy to the account's library and probe it.
//  2. Create a profile bound to it (DefaultProxyID). A session or agent
//     session created with that profile's ID and no proxy ID launches
//     through this proxy.
//  3. Try to delete the proxy with IfUnused. The profile still uses it, so
//     the server answers 409 (*ConflictError, Problem["code"] ==
//     "proxy_used_by_profiles", with Problem["profiles_using"], a count)
//     and nothing is deleted.
//  4. Unbind the profile (ClearDefaultProxyID), then delete the proxy with
//     IfUnused again: now it goes.
//  5. Delete the example profile.
//
// A proxy is chosen when a session is created, never attached to one that is
// already running. The proxy routes need an API key with the account_owner
// scope.
//
// Run with:
//
//	DRIFTSTACK_API_KEY=ds_live_... \
//	  DRIFTSTACK_PROXY_HOST=proxy.example.com \
//	  DRIFTSTACK_PROXY_PORT=1080 \
//	  go run ./examples/egress_flow
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"

	driftstack "github.com/driftstackdev/driftstack-go"
)

func main() {
	apiKey := os.Getenv("DRIFTSTACK_API_KEY")
	proxyHost := os.Getenv("DRIFTSTACK_PROXY_HOST")
	proxyPortStr := os.Getenv("DRIFTSTACK_PROXY_PORT")
	if apiKey == "" || proxyHost == "" || proxyPortStr == "" {
		log.Fatal("DRIFTSTACK_API_KEY + DRIFTSTACK_PROXY_HOST + DRIFTSTACK_PROXY_PORT required")
	}
	proxyPort, err := strconv.Atoi(proxyPortStr)
	if err != nil {
		log.Fatalf("DRIFTSTACK_PROXY_PORT not numeric: %v", err)
	}

	client := driftstack.New(apiKey)
	ctx := context.Background()

	// 1. Save the proxy (flat body; a password is write-only) and probe it.
	saved, err := client.Egress.CreateProxy(ctx, &driftstack.AccountProxyInput{
		Label:  fmt.Sprintf("example %s", proxyHost),
		Scheme: "socks5",
		Host:   proxyHost,
		Port:   proxyPort,
	})
	if err != nil {
		log.Fatalf("CreateProxy: %v", err)
	}
	fmt.Printf("Saved proxy id=%s label=%s scheme=%s\n", saved.ID, saved.Label, saved.Scheme)
	if probe, perr := client.Egress.TestProxy(ctx, saved.ID); perr == nil {
		fmt.Printf("Reachability: ok=%v latency_ms=%d reason=%s\n", probe.Ok, probe.LatencyMs, probe.Reason)
	}

	// 2. Bind it to a new profile.
	profile, err := client.Profiles.Create(ctx, &driftstack.CreateProfileRequest{
		Name:           "egress_flow example",
		DefaultProxyID: saved.ID,
	})
	if err != nil {
		log.Fatalf("Profiles.Create: %v", err)
	}
	fmt.Printf("Profile id=%s proxy_choice=%s\n", profile.ID, profile.ProxyChoice)

	// 3. A delete that refuses a proxy in use.
	proxyDeleted := false
	err = client.Egress.DeleteProxy(ctx, saved.ID, &driftstack.DeleteProxyOptions{IfUnused: true})
	var conflict *driftstack.ConflictError
	switch {
	case err == nil:
		// Only a server older than IfUnused deletes here.
		proxyDeleted = true
		fmt.Println("Deleted: this server does not know if_unused.")
	case errors.As(err, &conflict) && conflict.Problem["code"] == "proxy_used_by_profiles":
		fmt.Printf("Refused: %v profile(s) use the proxy.\n", conflict.Problem["profiles_using"])
	default:
		log.Fatalf("DeleteProxy: %v", err)
	}

	// 4. Unbind, then the same delete succeeds.
	unbound, err := client.Profiles.Update(ctx, profile.ID, &driftstack.UpdateProfileRequest{
		ClearDefaultProxyID: true,
	})
	if err != nil {
		log.Fatalf("Profiles.Update: %v", err)
	}
	fmt.Printf("Profile proxy_choice=%s\n", unbound.ProxyChoice)
	if !proxyDeleted {
		if err := client.Egress.DeleteProxy(ctx, saved.ID, &driftstack.DeleteProxyOptions{IfUnused: true}); err != nil {
			log.Fatalf("DeleteProxy: %v", err)
		}
		fmt.Printf("Deleted proxy id=%s\n", saved.ID)
	}

	// 5. Clean up.
	if err := client.Profiles.Delete(ctx, profile.ID, &driftstack.DeleteProfileOptions{Permanent: true}); err != nil {
		log.Fatalf("Profiles.Delete: %v", err)
	}
}
