# Test a desktop package

Open [Actions → Desktop tests](https://github.com/QuackEditor/Quack/actions/workflows/interactive-debug.yml) and click **Run workflow**. Choose the OS and CPU. Leave **source** selected to build the chosen revision and run the entire suite. Only one target runs. The job ends when the checks finish, with a default timeout of 30 minutes. Use **Cancel workflow** to stop it early.

To test a previous package, select **artifact** and enter the number after `/actions/runs/` in its build URL. Use a successful **source** run on `main` for the same OS and CPU. For example, an ARM64 Mac requires a `package-darwin-arm64` artifact. The workflow checks the repository, workflow, branch, event, commit and artifact digest. It rejects missing, expired and mismatched packages. It checks the executable’s OS and CPU before launch and verifies the embedded revision when present.

## Reading the results

Start with the **run summary**. A green check can also mean the runner only supported partial coverage.

- **Passed** means the extracted app accepted OS mouse and keyboard events, the screen and file checks passed, and the recording decoded.
- **Partial** means the desktop blocked input or capture. The summary gives the reason. A separate diagnostic build of the test commit ran the editing and recovery checks using editor events and OpenGL readback. It skips the native duck and window checks.
- **Failed** means setup, packaging or a check failed. A wrong edit, crash or failed comparison fails the run. Review the last screenshot and the failed step.

The **package** link downloads the archive. **Evidence** contains the checksum, platform and executable metadata, plus numbered PNGs, a timed `recording.gif`, `quack.log` and `result.json` under `native/` and, when needed, `internal/`. Failed runs keep available evidence. The test uses disposable files, settings and drafts.

The suite clicks a file, types a unique marker, saves, closes and reopens it, then switches tabs, scrolls with the minimap and opens a project search result. It renames that file, picks Monokai and makes an unsaved edit.

On macOS, ScreenCaptureKit records the whole Quack window at half resolution on a dedicated queue. The driver switches to Finder and back, then clicks between two overlapping Quack editors with an unsaved draft in the first. Each test checks both focus loss and return. Compare the `focused`, `unfocus` and `refocus` screenshots under `02` and `14j` for the largest changes in each direction. The driver also drags the right and bottom edges separately and captures each smaller window before releasing the mouse. The text must stay in the same place at both sizes.

The native driver checks that a left click on the duck keeps the project open and a drag moves the window. It right-clicks the duck and chooses **Switch Project**, first with a forced session write failure and then with a writable session. It checks that the editor stays open on failure. On success it verifies that the same window resizes to the usual welcome size and that reopening the project restores its size and draft. On Xvfb it also checks that the welcome screen is centered and the editor returns to its saved position. It uses **New Window** to open a different project and checks the middle-click shortcut separately. Source builds also run Go tests for the gestures, menu, window geometry and recovery on every platform.

The suite restarts after a clean shutdown with unsaved edits. It sends `SIGTERM` on X11, clicks the red close button on macOS and uses `Ctrl+Q` on Windows. It then makes another edit, waits for that edit to appear in the automatic session checkpoint, forcibly stops the process and restarts again. Both times it checks that the original file stays unchanged until an explicit save and compares the exact saved bytes.

## Windows touchpad

On Linux, `make test` replays synthetic XInput2 motion and synchronized resizes through the SDL3 event queue and the editor's input adapter. It checks fractional wheel deltas, duplicate suppression during drags, timestamps and long text input without an X server.

Windows source runs replay grouped two-finger frames, fractional movement and inertia. They also send small wheel deltas and full notches through a Windows SDL window. These checks use simulated input.

Pan slowly over the editor and open **Settings → Preferences → Editor → Scrolling**. **Last input** below the scroll controls shows the most recent event and its horizontal and vertical deltas. For whole steps it also shows the multiplier used for that event. At the default settings, compare isolated steps (0.10×) with a fast swipe (up to 3×). For a full trace, run `.\quack.exe -trace-file "$env:TEMP\quack-scroll.log" .` in PowerShell. Pan over the editor and file tree, flick and tap to stop, then close Quack. Inspect the new `scroll` lines with `Get-Content "$env:TEMP\quack-scroll.log" -Tail 40`. The startup line only identifies which input APIs were available. The file is appended on each run and can contain filenames.

- `PrecisionTouchpad` and `DirectManipulation` report movement in physical pixels.
- `wheel` reports fractions of a wheel notch. Repeated values of `1.0000` or `-1.0000` during a slow pan indicate that only whole notches reached the editor.

## Test environments

| Target | Runner and input | Package |
| --- | --- | --- |
| Ubuntu 26.04 x64 and ARM64 (24.04 for release builds) | XTEST on Xvfb | `.tar.gz` |
| macOS 26 Apple Silicon and Intel | CoreGraphics events and window capture | `.zip` containing Quack.app |
| Windows Server 2025 x64 | SendInput and client-area capture | `.zip` containing quack.exe |
| Windows 11 ARM64 | SendInput and client-area capture on a temporary desktop | `.zip` containing quack.exe |
| FreeBSD 15.2 x64 | FreeBSD VM on Ubuntu, XTEST on Xvfb | `.tar.gz` |

Windows 11 setup can hold foreground focus on the runner. The ARM64 job switches to a temporary Win32 desktop, launches the test driver and Quack there, then restores the original desktop. The driver stops sending input if Quack loses focus. A blocked manual run can still collect diagnostics. A Windows ARM64 release requires a native pass.

On macOS the runner must already allow event posting and screen recording. The workflow leaves host privacy settings alone.

Both Mac runners sign the assembled app from the inside out with `codesign --sign -`. They verify the signature and display its details before creating the ZIP and again after extraction. A failed Mac test prevents the package upload. Ad-hoc signing needs no developer account, certificate or notarization.

For a future Developer ID release, provision the signing identity on both runners and set the repository variable `QUACK_MAC_SIGN_IDENTITY` to its name. This enables timestamps and the hardened runtime for executables. To also notarize, provision a `notarytool` keychain profile and set `QUACK_MAC_NOTARY_PROFILE` to its name. The packager submits a temporary ZIP, staples the accepted ticket to the app and creates the final ZIP. The same names work as environment variables for local packaging. Leave both unset for ad-hoc signing.

The hosted machines can use software OpenGL. The summary names the renderer. These runs check desktop functionality. They cannot establish hardware acceleration, frame rates, or behavior on every display. The Windows test adds a software GL driver only to its temporary test directory after checking the unpacked executable. The downloadable archive uses your system driver.

## BSD desktop tests

Run [BSD desktop tests](https://github.com/QuackEditor/Quack/actions/workflows/bsd.yml) to build FreeBSD 15.2, NetBSD 11.1 and OpenBSD 8.0 on amd64 and arm64. The six jobs run in parallel. Each uses one QEMU guest for the build and the desktop tests on Xvfb with software OpenGL. Release tags call the same workflow.

The FreeBSD ARM64 guest runs on QEMU's `cortex-a72` CPU. The default, `max`, emulates SVE and SME and damaged about 1 in 20 large copies in our tests. `copy.sh` compares the checksum of every file it copies in or out of a guest and tries three times.

The workflow caches each VM after installing packages. Changes to the workflows, BSD build script, SDL3 build script or Go module files on `main` refresh the caches. [Release tags can restore caches from the default branch](https://docs.github.com/en/actions/reference/workflows-and-actions/dependency-caching). After a long gap, run **BSD desktop tests** on `main` before tagging to warm any missing images.

NetBSD caches its OpenGL-enabled SDL3 installation separately for each architecture, guest package list and version of `scripts/build-sdl3.sh`. The workflow also caches Go build outputs by guest, native dependencies and Go module files. On an ARM64 cache miss, the Linux runner compiles pure Go dependencies for the target OS and CPU. Keep the host Go versions in `bsd.yml` aligned with the guests' `go version` output. A mismatch makes Go rebuild dependencies under emulation.

Every source build runs Go tests with `-count=1` and exercises the unpacked executable with XTEST mouse and keyboard events. The ARM64 recorder retries delayed screen changes for up to ten seconds per checkpoint. The BSD jobs also test the clipboard in both directions with `xclip` and use **Open** on a PNG to check the path received by a temporary desktop handler. These jobs require native input, a playable recording and a matching package checksum. Inspect the screenshots, recording, `quack.log` and `result.json` in the evidence artifact.

Linux developers can exercise the fallback with `go test -race -tags bsdrename ./...`. This checks the move algorithm locally. BSD file flags and the native graphics stack require the guests.

## Running a downloaded package

Extract the Actions download, then extract the archive inside it. Use a graphical session with OpenGL 3.3 and a system monospace font. Install Git for repository status and diffs.

- **macOS** includes native libraries and ripgrep. Gatekeeper may require [first-launch approval](user/install.md#macos). To specify a folder, run `./Quack.app/Contents/MacOS/quack .` in Terminal.
- **Windows** includes the matching DLLs and ripgrep. Keep them alongside the unsigned executable and run `.\quack\quack.exe .` from PowerShell.
- **Ubuntu** uses system graphics and font libraries. The archive includes a shared SDL3 library for systems without one. Follow the [Linux installation instructions](user/install.md#linux) with the archive from Actions.
- **FreeBSD** uses system libraries. Install them with `pkg install sdl3 harfbuzz freetype2 mesa-libs mesa-dri libglvnd ripgrep dejavu fontconfig glib xdg-utils`, then run `./quack/quack .` in an X session.
- **NetBSD and OpenBSD** use X11. The NetBSD archive includes SDL3 with OpenGL support. OpenBSD uses system SDL3. Follow the [NetBSD](user/install.md#netbsd) or [OpenBSD](user/install.md#openbsd) setup instructions.

Manual runs produce temporary CI builds. [Build and release](https://github.com/QuackEditor/Quack/actions/workflows/release.yml) runs the same suite on all twelve versioned archives before publishing a release. A push to `main` supersedes older automatic builds. After Linux checks pass, the new build includes all changes since the last published release. If `main` advances during package upload, the workflow discards the unpublished draft. Manually pushed tags still produce drafts for review.

GitHub sometimes has no machine free for a job, mostly on macOS ARM64. [Retry a release](https://github.com/QuackEditor/Quack/actions/workflows/retry-release.yml) then reruns the failed jobs, up to five attempts in all. It stops if a job failed for another reason. [GitHub’s Actions terms](https://docs.github.com/en/site-policy/github-terms/github-terms-for-additional-products-and-features#actions) prohibit remote desktops. This workflow provides automated tests with read-only repository access. It exposes no network service and needs no user-provided secrets.
