# Driftstack Go SDK

iPhone Safari browser automation, called from Go. Single-package, zero non-stdlib runtime dependencies, context-aware throughout.

> **Status:** published as a tagged pre-1.0 module. Commit `go.mod` and `go.sum` for reproducible deployments.

> **Where this module lives.** `github.com/driftstackdev/driftstack-go` is the
> module path and where `go get` installs it from, starting with v0.5.0
> (published 2026-09-30). v0.4.0 and earlier were published from
> `packages/sdk-go` of the `driftstack-api` repository and stay installable at
> that path, which receives no new versions; the 0.5.0 entry in the CHANGELOG
> has the steps to move. Development continues in `packages/sdk-go` of
> `driftstack-api`; every publication goes to
> [github.com/driftstackdev/driftstack-go](https://github.com/driftstackdev/driftstack-go).

## Install

```bash
go mod init example.com/first
go get github.com/driftstackdev/driftstack-go@latest
```

The first line is for an empty folder. If yours already has a `go.mod`, leave it out.

Requires Go 1.22+ (the module's `go.mod` declares `go 1.22`; uses `errors.As`, `context.Cancel*`, and the `slices` package).

### Versions

Install normally. The version you `go get` is written into your `go.mod` and
does not move until you run `go get -u` — which is what you want, because while
the module is `0.x` a minor version can change the surface and a patch never
does. Read the CHANGELOG before moving to a new minor. `go.sum` already makes
the build reproducible, so there is nothing further to pin.

## Quickstart

An agent session is an iPhone Safari browser in the cloud that an AI drives
for you. Every agent session goes out through one of your saved proxies, so
the create names its id (list them with `client.Egress.ListProxies`, using a key with the
`account_owner` scope).

```go
package main

import (
    "context"
    "fmt"
    "log"
    "time"

    driftstack "github.com/driftstackdev/driftstack-go"
)

func main() {
    // log.Fatal never runs a defer, so the work and the close are in drive.
    if err := drive(); err != nil {
        log.Fatal(err)
    }
}

func drive() error {
    client := driftstack.New("ds_live_…")
    defer client.Close()

    ctx := context.Background()
    agent, err := client.AgentSessions.Create(ctx, &driftstack.CreateAgentSessionRequest{
        Mode:    "ai",
        ProxyID: "<proxy id>",
    }, nil)
    if err != nil {
        return err
    }
    defer client.AgentSessions.Close(context.Background(), agent.ID)

    // Wait up to two minutes for its browser: Status is "active" from the
    // start, so read IsReady.
    for i := 0; i < 60; i++ {
        s, err := client.AgentSessions.Get(ctx, agent.ID)
        if err != nil {
            return err
        }
        if s.Status == "closed" {
            reason := "unknown"
            if s.ClosedReason != nil {
                reason = *s.ClosedReason
            }
            return fmt.Errorf("the session did not start: %s", reason)
        }
        if s.IsReady() {
            break
        }
        time.Sleep(2 * time.Second)
    }
    reply, err := client.AgentSessions.Message(ctx, agent.ID,
        "Open https://example.com and tell me the page title.",
        &driftstack.MessageOptions{IdempotencyKey: "quickstart-" + time.Now().Format(time.RFC3339Nano)})
    if err != nil {
        return err
    }
    log.Printf("%s: %s", reply.Kind, reply.Answer)
    return nil
}
```

### AI or manual: the `Mode` field

`Mode` is optional (left empty it is not sent) and the server defaults it to
`"ai"`: the AI drives the browser, and the session refuses taps and typing from
the desktop app (`409`, "input-event requires mode='manual' or 'pair'"). You
can **Watch** it in the app, but tapping the screen does nothing until someone
switches it to Manual in the session window. A program that starts a session
for a person to drive themselves should create it in `manual` mode:

```go
session, err := client.AgentSessions.Create(ctx, &driftstack.CreateAgentSessionRequest{
    Mode:    "manual",
    ProxyID: "<proxy id>",
}, nil)
// Open it in the desktop app (Sessions → Watch, or driftstack://session/open?session_id=<id>) and tap.
```

`manual` works on every plan, the trial included. A manual session runs no AI
turns: `Message` records your note and answers `Kind == "logged-manual"`.

## Resources

The endpoints a program calls are typed methods on resource accessors. All take `context.Context` first.

| Accessor                  | Methods                                                                                                                                                                                                                                                                                                           |
| ------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `client.Sessions`         | `Create`, `List`, `Iterate`, `Get`, `Destroy`; on hosted Driftstack `Navigate`, `Interact`, `Wait`, `GetState`, `Capture` and `Extract` answer 503 (see below); `Search` and `Login` are not available yet (503 on every deployment)                                                                              |
| `client.AgentSessions`    | `Create`, `Get`, `List`, `Iterate`, `Message`, `RunSteps`, `GetCapture`, `ListFrames`, `Transcript`, `Stop`, `Close`, `Reopen`, `AddTokens`, `RegisterSecret`, `ListSecrets`, `DeleteSecret`, `LivekitToken`, `Resume`; `SetEgress` is not available yet (run AI tasks in a browser — see "Run an AI task" below) |
| `client.Archetypes`       | `List` (the device + iOS + Safari combinations you can choose from)                                                                                                                                                                                                                                               |
| `client.Egress`           | `ListProxies`, `CreateProxy`, `UpdateProxy`, `DeleteProxy`, `TestProxy` (reusable proxy CRUD); `AttachToSession` and `GetSessionProxy` are retired (they answer 410; set the proxy when you create the session)                                                                                                   |
| `client.Profiles`         | `Create`, `List`, `Iterate`, `Get`, `Update`, `Delete`, `ListTrash`, `Restore`, `Purge`, `Launch`, `Clone`, `Export`, `Import`, `Trim`, `Activity`                                                                                                                                                                |
| `client.ProfileSnapshots` | `Capture`, `ListForProfile`, `List`, `Iterate`, `Get`, `Restore`, `Delete`                                                                                                                                                                                                                                        |
| `client.Recipes`          | `Create`, `List`, `Iterate`, `Get`, `Delete`, `Suggest` (snapshot and manage an agent-session's intent_log; no execute method)                                                                                                                                                                                    |
| `client.Usage`            | `CurrentPeriod`, `Series`                                                                                                                                                                                                                                                                                         |
| `client.Webhooks`         | `Create`, `List`, `Get`, `Update`, `Delete`, `ListDeliveries`, `IterateDeliveries`, `ReplayDelivery`, `RotateSecret`, `ReEnable`, `SendTest`                                                                                                                                                                      |
| `client.Account`          | `Whoami` (the account, key, tier and scopes behind this key), `RateLimits`, `Limits`, `GetBundledLlmStatus`, `ListCredentials`; `Me` is deprecated                                                                                                                                                                |
| `client.Support`          | `Create`, `List`, `Get`, `AddMessage`, `MarkRead`, `Close` (your support conversations)                                                                                                                                                                                                                           |

On hosted Driftstack every session goes out through one of your saved proxies:
`Sessions.Create` without a `ProxyID` is refused with a 422
`*ProxyRequiredError`, and the step-by-step `Sessions` operations (`Navigate`,
`Interact`, `Wait`, `GetState`, `Capture`, `Extract`) answer 503 on a session
created with one. Drive pages with `client.AgentSessions` instead:
`RunSteps` for steps you write, `Message` for a task in plain words.

`client.Egress.DeleteProxy` without options answers 409
`proxy_used_by_profiles` and deletes nothing while a profile uses the proxy
(`IfUnused: true` asks for exactly that); with `Force: true` it deletes and
detaches it. `DefaultProxyID` on a profile
create or update binds a saved proxy, and `ClearDefaultProxyID` on an update
unbinds it. The MCP tools `save_recipe_from_session`, `list_recipes` and
`export_script` work on the same recipes as `client.Recipes`; none deletes one.

API keys, team members, billing and orders, sign-in, two-factor, email
preferences, legal acceptance and the audit log are managed in the
[Driftstack dashboard](https://app.driftstack.io), not through this module.

Discriminated-union builders (`NewTapAction`, `NewSelectorCondition`, etc.) live in `types.go` for `Interact` and `Wait` requests.

## Error handling

Every server `application/problem+json` response maps to a typed Go error. Use `errors.As` for the structured payload, `errors.Is` for category matching.

```go
import "errors"

s, err := client.AgentSessions.Create(ctx,
    &driftstack.CreateAgentSessionRequest{Mode: "ai", ProxyID: os.Getenv("DRIFTSTACK_PROXY_ID")},
    nil)
if err != nil {
    var rl *driftstack.RateLimitError
    if errors.As(err, &rl) {
        time.Sleep(time.Duration(rl.RetryAfterSeconds) * time.Second)
        return
    }

    var cle *driftstack.ConcurrencyLimitError
    if errors.As(err, &cle) {
        log.Printf("at concurrent ceiling: %d/%d", cle.CurrentSessions, cle.Limit)
        return
    }

    if errors.Is(err, driftstack.ErrAuth) {
        log.Fatal("API key bad")
    }
    log.Fatal(err)
}
```

The full hierarchy lives in `errors.go`; the URI → type mapping is in `error_mapping.go`.

Many refusals also carry a `code` that says which one it is, such as `proxy_required`, `plan_ended` or `provisioning_limit`. Read it from the typed error's `Problem["code"]` once `errors.As` has matched it, and branch on it, not on the `detail` sentence. Each error type's doc comment lists the codes it can carry, and the [errors reference](https://docs.driftstack.io/reference/errors/) lists them all.

## Retry

Default: 3 retries with exponential backoff and full jitter, only for a request that is safe to send again (GET, HEAD, PUT, DELETE, and a POST only from `AgentSessions.Create`, `AgentSessions.Reopen` and `Egress.CreateProxy` when you set an idempotency key); every other POST (`Profiles.Create` among them: it takes no key), every PATCH, any request to a `secrets` path, and the streamed `Message`, `RunSteps` and `Transcript` calls are always sent once. Honours `Retry-After` on `*RateLimitError`. Retryable: `*TransportError` (including a non-2xx answer whose body is not a problem document, such as a proxy's HTML error page), `*RateLimitError` (429), `*InternalError` — the plain 500 — `*SessionNotReadyError` (409, the browser is still starting) and `*MaintenanceError` (503, a booked maintenance window). Other typed errors propagate immediately, and so do the other 5xx kinds such as `*DriverError` (a 502, and the 503 for a step-by-step `Sessions` operation on hosted Driftstack), where retrying would not help; an unrecognised problem type is an `*UnknownError` and is not retried. `IsRetryable` is the exported predicate the loop uses.

```go
client := driftstack.New(
    "ds_live_…",
    driftstack.WithRetry(driftstack.RetryConfig{
        MaxRetries:        5,
        InitialDelay:      500 * time.Millisecond,
        MaxDelay:          10 * time.Second,
        BackoffMultiplier: 2.0,
    }),
)

// Disable entirely:
client = driftstack.New("…", driftstack.WithRetry(driftstack.RetryConfig{Disabled: true}))
```

`context.Cancel` aborts the retry loop between attempts; the in-flight request is cancelled by the inner `http.NewRequestWithContext` chain.

For a streamed browser turn, set
`&driftstack.MessageOptions{IdempotencyKey: "…"}` and reuse the key only for
an ambiguous retry of the exact same session/message/approvals/BYOK request. A
completed turn replays without executing its browser actions again; changed or
still-running turns fail closed.

A turn is never retried automatically. A refusal raised **before the turn did
any work** gives the key back, so the **same** key runs the turn once the cause
is gone: a 409 `TurnInProgress()`, a 429, a 402, a 403 about the plan's AI or
the model (`RequiresOwnKey()`), and a 502 whose `KeyRejected()` is false. So
does a `*ConflictError` whose `IdempotencyStatus()` is `"in_progress"` — the
first attempt is still being resolved. Every other answer is final for its key:
a completed turn, a failure after the turn started, a rejected own key
(`KeyRejected()`), a 500, a `"refuse"` result, and the 409 for a closed or
paused session. Those need a **new** key.

## Run an AI task

```go
// Every agent session goes out through one of your saved proxies: set ProxyID.
// client.Egress.ListProxies lists them. Left empty, Create returns a
// *ProxyRequiredError and nothing is created.
session, err := client.AgentSessions.Create(ctx,
    &driftstack.CreateAgentSessionRequest{Mode: "ai", ProxyID: os.Getenv("DRIFTSTACK_PROXY_ID")},
    &driftstack.CreateOptions{IdempotencyKey: newKey()})
if err != nil {
    return err
}
defer client.AgentSessions.Close(ctx, session.ID)
// Poll Get until session.IsReady() before sending (Status is "active" from the start).

resp, err := client.AgentSessions.Message(ctx, session.ID,
    "Open https://driftstack.io/examples/shop/ and tell me the main heading.",
    &driftstack.MessageOptions{
        IdempotencyKey: newKey(),
        OnStep: func(step driftstack.AgentStepEvent) { // live progress
            fmt.Println(step.Index, step.Result.Kind)
        },
    })
if err != nil {
    return err
}
if resp.Kind == "plan-executed" {
    fmt.Println(resp.Answer, resp.Notice) // Notice set = the task is not finished yet
    results, _ := resp.ParsedResults()
    for _, r := range results {
        if r.Kind == "confirmation_required" {
            // To approve it, send the next message with
            // ApproveConsequentialActions: []driftstack.ConsequentialActionApproval{driftstack.ApprovalFor(r)}.
        }
    }
}
```

`OnEvent` receives the other progress events (`phase`, `plan`, `step_start`,
`answer`, `notice`; ignore names you do not recognise). When you asked for
information and none could be produced, `resp.AnswerUnavailable` says why.

When a turn ends before the task is finished, `resp.Notice` is the sentence to
show a person and `resp.NoticeReason` is the one word to switch on:
`step_limit`, `time_limit`, `budget_low`, `no_progress`, `repeated_step`,
`ai_unavailable`, `question` or `declined` — or, from a newer server, a value
this SDK has never heard of, so show `Notice` in the default branch.

A `capture` step's result carries a `CaptureID`; fetch the image as soon as the
turn ends, because screenshots are kept only briefly:

```go
results, _ := resp.ParsedResults()
for _, r := range results {
    if r.Kind == "success" && r.CaptureID != "" {
        shot, err := client.AgentSessions.GetCapture(ctx, session.ID, r.CaptureID)
        if err != nil {
            return err
        }
        name := "shot.png"
        if shot.ContentType == "image/jpeg" {
            name = "shot.jpg"
        }
        if err := os.WriteFile(name, shot.Bytes, 0o600); err != nil {
            return err
        }
    }
}
```

`Transcript` reads the conversation so far and then follows it live, so return
`false` when you have what you need (that closes the connection). To read only
what is there now:

```go
s, err := client.AgentSessions.Get(ctx, session.ID)
if err != nil {
    return err
}
if s.TranscriptLength > 0 {
    err = client.AgentSessions.Transcript(ctx, session.ID, nil,
        func(e driftstack.AgentTranscriptEvent) (bool, error) {
            fmt.Println(e.Index, e.Entry.Role, e.Entry.Body)
            return e.Index < s.TranscriptLength-1, nil
        })
}
```

Set `TranscriptOptions.LastEventID` (the last `Index` you saw) to carry on from
there. On a long session one call may stop before the end with a
`*TransportError`: the stream passed the SDK's 8 MiB response limit, or the
server closed it because the reader fell behind (a `transcript.error` event).
Call `Transcript` again with `LastEventID` set to the last `Index` you
received; nothing is lost or repeated.

AI refusals are typed: `*ForbiddenError` with `RequiresOwnKey()` (an Opus model
needs your own Anthropic key), `*ConflictError` with `TurnInProgress()` /
`SessionStatus()` / `ClosedReason()`, `*RateLimitError` (the message rate, or
too many AI turns running at once — wait `RetryAfterSeconds`, then send the
same request again, the same idempotency key and all), and the
`ErrBundledLlmBudgetExhausted`, `ErrBundledLlmConsentRequired` and
`ErrByokAnthropicRequired` sentinels — the last with `KeyRejected()`,
`KeySource()` and `KeyRejectedReason()` when Anthropic refused your own key. On
`Stop`, `(*FeatureUnavailableError).StopUnconfirmed()` means the stop could not
be confirmed: call `Stop` again. See
[`examples/agent_chat`](examples/agent_chat/main.go) for the complete flow.

## Webhook signature verification

Stripe-style HMAC-SHA256 over `<unix_seconds>.<raw_body>`. Constant-time comparison via `hmac.Equal`. 5-minute default tolerance.

```go
http.HandleFunc("/driftstack-webhook", func(w http.ResponseWriter, r *http.Request) {
    body, _ := io.ReadAll(r.Body)
    if !driftstack.VerifyWebhookSignature(body, r.Header.Get("X-Driftstack-Signature"), os.Getenv("DRIFTSTACK_WEBHOOK_SECRET")) {
        http.Error(w, "", http.StatusUnauthorized)
        return
    }
    // ... process event ...
    w.WriteHeader(http.StatusNoContent)
})
```

A complete stdlib-only receiver lives in [`examples/webhook_receiver`](examples/webhook_receiver/main.go).

## Examples

- [`quickstart`](examples/quickstart/main.go) — run an agent session through one of your saved proxies: create, wait until it is ready, give it a task, close.
- [`agent_chat`](examples/agent_chat/main.go) — run an AI task: create, wait until ready, send a task with live progress, handle each result kind (answer, notice, approvals), close.
- [`claude_tool_loop`](examples/claude_tool_loop/main.go) — an outside model drives a session: Claude tool use with two tools (run steps, read the page state); the program creates and closes the session.
- [`openai_tool_loop`](examples/openai_tool_loop/main.go) — the same loop with OpenAI function calling.
- [`profile_management`](examples/profile_management/main.go) — persistent profiles: create, update, clone, iterate, delete.
- [`pagination`](examples/pagination/main.go) — cursor pagination over list endpoints.
- [`egress_flow`](examples/egress_flow/main.go) — save a SOCKS5 proxy, bind it to a profile, delete it only once no profile uses it. A proxy is chosen when a session is created, never attached to a running one.
- [`egress_openvpn`](examples/egress_openvpn/main.go) — save your `.ovpn` file as a proxy and start a session through it. While no machine takes a VPN, the save is refused with a 409 `*ConflictError` (`Problem["code"] == "vpn_egress_not_available_yet"`), and so is a session through a proxy saved earlier. Then use a SOCKS5 proxy, set as `ProxyID` at create.
- [`error_handling`](examples/error_handling/main.go) — `errors.As` + `errors.Is` patterns and a custom retry loop.
- [`webhook_receiver`](examples/webhook_receiver/main.go) — stdlib HTTP receiver verifying signatures + dispatching by event type.
- [`goroutine_pool`](examples/goroutine_pool/main.go) — fan out N concurrent agent sessions with a worker pool, each through your saved proxy.
- [`scraping_pipeline`](examples/scraping_pipeline/main.go) — small target-list → agent-session-per-target → answer + screenshot pipeline.

## Configuration

```go
client := driftstack.New(
    apiKey,
    driftstack.WithBaseURL("https://api.driftstack.dev"),  // default
    driftstack.WithRetry(driftstack.DefaultRetry()),       // default
    // driftstack.WithTimeout(30 * time.Second),           // a limit of your own, for a start too (see below)
    // driftstack.WithHTTPClient(myCustomClient),          // BYO transport: an *http.Client, with its own limits
)
```

Without `WithTimeout`, a call may take 30 seconds, and one that starts a browser 75:
`Sessions.Create`, `AgentSessions.Create`, `AgentSessions.Reopen` and `Profiles.Launch`.
A timeout you set holds for these four too, so keep it above 60 seconds when the same client
starts browsers. The limit covers a call's retries too.

## Development

```bash
go build ./...
go test ./...
go vet ./...
```

The OpenAPI 3.1 spec produced by the server is at <https://api.driftstack.dev/openapi.json>. Types in `types.go` are hand-maintained against it (oapi-codegen is not used: current versions don't support OpenAPI 3.1 nullable shorthand).

## License

MIT.
