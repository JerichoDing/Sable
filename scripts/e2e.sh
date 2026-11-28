#!/usr/bin/env bash
# End-to-end run of Sable's main flows against the compiled sidecar and the
# real Pi SDK. Models are served by in-process local fixtures: no network,
# no credentials, and data stays in per-test temporary HOME directories
# (SABLE_ENV=test), so ~/.sable, ~/.sable-dev and ~/.sable-test are untouched.
#
#   scripts/e2e.sh          main flows (about 1 minute)
#   scripts/e2e.sh --full   also run every Go and sidecar unit test
set -euo pipefail
cd "$(dirname "$0")/.."

full=0
[[ "${1:-}" == "--full" ]] && full=1

step() { printf '\n==> %s\n' "$*"; }

step "Build sidecar"
(cd sidecar && bun install --frozen-lockfile >/dev/null && bun run typecheck && bun run build)

export MYGO_PI_SIDECAR="$PWD/sidecar/dist/pi-sidecar" # opt-in gates use this binary

step "Compile Go"
go build ./...
go vet ./internal/...

# Each entry: package | test pattern | flow it covers.
flows=(
  "./internal/pi|TestConnectHandshake|Sidecar handshake and auth"
  "./internal/pi|TestSessionEventStream|Session streaming"
  "./internal/pi|TestSessionArchiveAndRunIdentityRoundTrip|Session archive and run identity"
  "./internal/pi|TestScopedReceiptSurvivesSidecarKillWithoutRepeatingSDKWork|Run receipts across sidecar restarts"
  "./internal/pi|TestNativeCrossLanguageRoundTripAndAbort|Native tools (browser/computer/team bridge)"
  "./internal/pi|TestTransportPluginRealSessionRoundTrip|Plugins in a real session"
  "./internal/pi|TestCompiledSidecarDeferredMCPCodemodeAndToolSearch|Deferred MCP with codemode and tool_search"
  "./internal/chat|TestPiSDKChatUI|Single chat UI: select actual reasoning effort, drop text and images, check model support, send, stop, approve, generate a sidebar title, search and resume through the Pi SDK"
  "./internal/chat|TestProjectMemoryFromChat|Project chat learns decisions, applies corrections, and isolates recall across projects"
  "./internal/chat|TestComposerBotQueueStopAndResume|Bot composer: queue, stop and resume (SQLite Host, fixture transport)"
  "./internal/team|TestHostRealSDKBotConfigurationChangesBeforeNextRun|Bot private turn effort, instructions and memory reach the model"
  "./internal/team|TestHostRealSDKCancellationAndDisconnect|Cancel and disconnect"
  "./internal/team|TestHostRealSDKExplicitResumeCreatesNewLinkedRun|Resume an interrupted run"
  "./internal/team|LostTerminalWithoutReplay|Reconcile lost results without replay"
  "./internal/team|TestHostRealSDKQuiescesUnknownWithoutStoppingAnotherBot|Isolation between Bots"
  "./internal/team|TestHostRealSDKBotAutomationGrantEnforced|Bot automations and grants"
  "./internal/team|TestCapabilityRealSDKAssignmentIsolationAndRevocation|Capabilities assign and revoke"
  "./internal/team|TestSideQuestionRealSDKZeroToolsAndUnchangedSource|Side questions"
  "./internal/app|TestE2EGroupLifecycleRealSidecar|Group: create, goal, dispatch, @all, paging, run record, archive, restore"
  "./internal/app|TestE2ENativeBridgeV2PlanningVaultAutomationRealSidecar|NativeBridge v2: planning SQLite, Obsidian vault_open, and unified automation"
)

failed=()
for f in "${flows[@]}"; do
  IFS='|' read -r pkg pattern title <<<"$f"
  step "$title"
  # A skipped or unmatched flow counts as a failure: e2e must actually run.
  if ! out=$(go test -count=1 -timeout 5m -v -run "$pattern" "$pkg" 2>&1); then
    echo "$out" | tail -30
    failed+=("$title")
  elif grep -q -- "--- SKIP" <<<"$out" || ! grep -q -- "--- PASS" <<<"$out"; then
    echo "$out" | grep -E -- "--- (SKIP|PASS)|no tests" || echo "no test matched $pattern"
    failed+=("$title (skipped)")
  else
    grep -E -- "^--- PASS" <<<"$out"
  fi
done

if (( full )); then
  step "Go unit tests"
  go test -count=1 ./internal/... || failed+=("Go unit tests")
  step "Sidecar unit tests"
  (cd sidecar && bun test) || failed+=("Sidecar unit tests")
fi

echo
if (( ${#failed[@]} )); then
  echo "E2E FAILED (${#failed[@]}):"
  printf '  - %s\n' "${failed[@]}"
  exit 1
fi
echo "E2E passed: ${#flows[@]} flows."
