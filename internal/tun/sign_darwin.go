//go:build !ios

package tun

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// signedApart reports whether the installed copy is signed under an
// identifier without a dot while the bundled core has one with a dot.
// macOS 27 shows the kernel's socket list only to the latter (see
// core.BinName), so such a copy, which versions before the bundled core
// was renamed made of a release build, runs TUN but matches no rule for an
// application. A copy whose identifier cannot be read is left alone.
func signedApart(bundled, installed string) bool {
	a, b := identifier(bundled), identifier(installed)
	return strings.Contains(a, ".") && b != "" && !strings.Contains(b, ".")
}

// identifier is the code-signing identifier of the program at bin, "" when
// it has none or codesign cannot say.
func identifier(bin string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// codesign -d prints to standard error.
	out, _ := exec.CommandContext(ctx, "/usr/bin/codesign", "-d", "-v", bin).CombinedOutput()
	for _, line := range strings.Split(string(out), "\n") {
		if id, ok := strings.CutPrefix(line, "Identifier="); ok {
			return strings.TrimSpace(id)
		}
	}
	return ""
}

// memoryEntitlement lets the core run machine code it makes itself under
// the hardened runtime, which a release build is signed with: EasyTier,
// in the core, is WebAssembly compiled as it starts, and without the
// entitlement macOS kills the core there (#684). See core.entitlements.plist.
const memoryEntitlement = "com.apple.security.cs.allow-unsigned-executable-memory"

// lacksMemory reports whether the installed copy is signed without
// memoryEntitlement while the bundled core has it: a copy made before the
// bundled core was given it. A copy whose signature cannot be read is
// left alone.
func lacksMemory(bundled, installed string) bool {
	has, ok := entitled(bundled)
	if !ok || !has {
		return false
	}
	has, ok = entitled(installed)
	return ok && !has
}

// entitled is whether the program at bin is signed with
// memoryEntitlement; ok is false when codesign cannot say.
func entitled(bin string) (has, ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/codesign", "-d", "--entitlements", "-", bin).CombinedOutput()
	return strings.Contains(string(out), memoryEntitlement), err == nil
}
