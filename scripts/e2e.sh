#!/usr/bin/env bash
# End-to-end run of Sable's main flows. Agent flows use the compiled sidecar
# and real Pi SDK; the team-creation UI flow uses its isolated team store.
# Models are served by in-process local fixtures: no network,
# no credentials, and data stays in per-test temporary HOME directories
# (SABLE_ENV=test), so ~/.sable, ~/.sable-dev and ~/.sable-test are untouched.
#
#   scripts/e2e.sh          main flows (about 1 minute)
#   scripts/e2e.sh --full   also run every Go and sidecar unit test
set -euo pipefail
cd "$(dirname "$0")/.."

case "$#:${1:-}" in
  0:) full=0 ;;
  1:--full) full=1 ;;
  *) echo "Usage: scripts/e2e.sh [--full]" >&2; exit 2 ;;
esac

step() { printf '\n==> %s\n' "$*"; }

if [[ "$(uname -s)" == Darwin ]]; then
  step "Close previous Sable test windows"
  scripts/close-test-windows.sh
fi

step "Build sidecar"
(cd sidecar && bun install --frozen-lockfile >/dev/null && bun run typecheck && bun run build)

export MYGO_PI_SIDECAR="$PWD/sidecar/dist/pi-sidecar" # opt-in gates use this binary

step "Compile Go"
go build ./...
go vet ./internal/...

# Each entry names one top-level test. A similarly named test cannot stand in for it.
flows=(
  "./internal/app|TestBrowserAddressSearchRedirectDraftAndExternalHandoff|Browser UI: search, draft retention and explicit handoff (test host)"
  "./internal/app|TestCindyProjectRunRecoveryRealSDK|Multi-directory project, active-run model change, authentication failure and draft-preserving retry"
  "./internal/pi|TestConnectHandshake|Sidecar handshake and auth"
  "./internal/pi|TestSessionEventStream|Session streaming"
  "./internal/pi|TestSessionArchiveAndRunIdentityRoundTrip|Session archive and run identity"
  "./internal/pi|TestScopedReceiptSurvivesSidecarKillWithoutRepeatingSDKWork|Run receipts across sidecar restarts"
  "./internal/pi|TestNativeCrossLanguageRoundTripAndAbort|Native tools (browser/computer/team bridge)"
  "./internal/pi|TestTransportPluginRealSessionRoundTrip|Plugins in a real session"
  "./internal/pi|TestCompiledSidecarDeferredMCPCodemodeAndToolSearch|Deferred MCP with codemode and tool_search"
  "./internal/chat|TestPiSDKChatUI|Single chat UI: reasoning, attachments, workspace context selection, send, stop, approval, plan, automatic and full access modes, title, project link, latest preview, pin, rename, project grouping, archived search, restore, persistent message topics, and message ID navigation and live/read-only deletion through the Pi SDK"
  "./internal/chat|TestProjectMemoryFromChat|Project chat learns decisions, applies corrections, and isolates recall across projects"
  "./internal/app|TestMemoryCreateAndArchiveRealSidecar|Memory page creates without overwriting and confirms archival against the real sidecar"
  "./internal/app|TestConnectorFormRealSidecarLifecycle|Connector form saves, edits and removes a local MCP service through the real sidecar"
  "./internal/app|TestSidebarFileResultOpensPreview|Sidebar file search opens a real project file"
  "./internal/app|TestMessageLinkReadOnlyRealSidecar|Copy a message link and edit a message through read-only history"
  "./internal/app|TestProjectWithoutTeamOffersTeamCreation|Create a team from an empty project and reference its Main Bot"
  "./internal/chat|TestComposerBotQueueStopAndResume|Bot composer: queue, stop and resume (SQLite Host, fixture transport)"
  "./internal/team|TestHostRealSDKBotConfigurationChangesBeforeNextRun|Bot private turn mode, effort, instructions and memory reach the model"
  "./internal/team|TestHostRealSDKScopedModelSelection|Bot session model selection, authorization and cold restore"
  "./internal/team|TestHostRealSDKBotWelcomeIsActionableAndScoped|Bot welcome replay, actions, deletion and context isolation"
  "./internal/app|TestBotWelcomeLinkBeforeFirstPromptRealSidecar|Bot welcome link and deletion before the first prompt"
  "./internal/team|TestProjectBotRealSDKUsesSeparateProjectContexts|Project Bot conversations use isolated project context, latest preview and authorized message editing and deletion"
  "./internal/app|TestProjectArchiveFilterRealSidecar|Project Bot scoped topics, rename, move, pin, archive, search, filter and restore"
  "./internal/team|TestHostRealSDKCancellationAndDisconnect|Cancel and disconnect"
  "./internal/team|TestHostRealSDKExplicitResumeCreatesNewLinkedRun|Resume an interrupted run"
  "./internal/team|TestHostTransportReconcilesLostTerminalWithoutReplay|Reconcile lost results without replay (fixture transport)"
  "./internal/team|TestHostRealSDKReconcilesLostTerminalWithoutReplay|Reconcile lost results without replay (real SDK)"
  "./internal/team|TestHostRealSDKQuiescesUnknownWithoutStoppingAnotherBot|Isolation between Bots"
  "./internal/team|TestHostRealSDKBotAutomationGrantEnforced|Bot automations and grants"
  "./internal/team|TestCapabilityRealSDKAssignmentIsolationAndRevocation|Capabilities assign and revoke"
  "./internal/team|TestSideQuestionRealSDKZeroToolsAndUnchangedSource|Side questions"
  "./internal/app|TestE2EGroupLifecycleRealSidecar|Group: create, goal, dispatch, @all, paging, run record, archive, restore"
  "./internal/app|TestE2ENativeBridgeV2PlanningVaultAutomationRealSidecar|NativeBridge v2: planning SQLite, Obsidian vault_open, and unified automation"
)

failed=()
for f in "${flows[@]}"; do
  IFS='|' read -r pkg test_name title <<<"$f"
  step "$title"
  # A skipped or unmatched flow counts as a failure: e2e must actually run.
  if ! out=$(go test -count=1 -timeout 5m -v -run "^${test_name}$" "$pkg" 2>&1); then
    echo "$out" | tail -30
    failed+=("$title")
  elif grep -q -- "--- SKIP" <<<"$out" || ! grep -q -- "^--- PASS: ${test_name} (" <<<"$out"; then
    echo "$out" | grep -E -- "--- (SKIP|PASS)|no tests" || echo "no test matched $test_name"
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
