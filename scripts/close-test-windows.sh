#!/usr/bin/env bash
# Quit the previous macOS test app, including its floating windows and tray.
set -euo pipefail
[[ "$(uname -s)" == Darwin ]] || exit 0

exec /usr/bin/osascript -l JavaScript <<'JXA'
ObjC.import('AppKit')

const apps = $.NSWorkspace.sharedWorkspace.runningApplications
const previous = []
for (let i = 0; i < apps.count; i++) {
    const app = apps.objectAtIndex(i)
    const id = ObjC.unwrap(app.bundleIdentifier) || ''
    // Packaged Sable Test and the isolated native QA bundles used by this repo.
    if (/^(?:tech\.bestfulfill\.sable\.(?:test|qa)|com\.sable\.test)(?:\.|$)/.test(id) ||
        /^tech\.bestfulfill\.sable\.prd\.qa\d*$/.test(id)) {
        previous.push(app)
    }
}
for (const app of previous) {
    app.terminate
}
const deadline = Date.now() + 10000
while (previous.some(app => !app.terminated)) {
    if (Date.now() >= deadline) {
        const pending = previous.filter(app => !app.terminated)
        throw Error('测试窗口尚未退出：' + pending.map(app => ObjC.unwrap(app.bundleIdentifier) + ' (PID ' + app.processIdentifier + ')').join(', '))
    }
    $.NSRunLoop.currentRunLoop.runUntilDate($.NSDate.dateWithTimeIntervalSinceNow(0.1))
}
console.log('已退出的 Sable 测试实例：' + previous.length)
JXA
