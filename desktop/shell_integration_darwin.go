//go:build darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func shellIntegrationLabel() string {
	return "Finder Quick Action (Right-Click → Quick Actions → Send with Bridge)"
}

func macWorkflowDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Services", "Send with Bridge.workflow"), nil
}

func isShellIntegrationInstalled() bool {
	dir, err := macWorkflowDir()
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(dir, "Contents", "document.wflow"))
	return err == nil
}

func installShellIntegration() error {
	dir, err := macWorkflowDir()
	if err != nil {
		return err
	}
	contentsDir := filepath.Join(dir, "Contents")
	if err := os.MkdirAll(contentsDir, 0o755); err != nil {
		return err
	}

	exe, err := os.Executable()
	if err != nil {
		exe = "/Applications/Bridge.app/Contents/MacOS/Bridge"
	}
	appBundle := "/Applications/Bridge.app"
	if idx := strings.Index(exe, ".app/Contents/"); idx > 0 {
		appBundle = exe[:idx+4]
	}

	script := `APP_BIN="` + appBundle + `/Contents/MacOS/Bridge"
if [ ! -x "$APP_BIN" ]; then APP_BIN="` + exe + `"; fi
if pgrep -x Bridge >/dev/null 2>&1; then
  "$APP_BIN" --send "$@"
elif [ -d "` + appBundle + `" ]; then
  open -a "` + appBundle + `" --args --send "$@"
else
  "$APP_BIN" --send "$@" &
fi`
	// Escape XML special characters in the embedded shell command.
	escapedScript := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(script)

	infoPlist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>NSServices</key>
	<array>
		<dict>
			<key>NSBackgroundColorName</key>
			<string>background</string>
			<key>NSIconName</key>
			<string>NSActionTemplate</string>
			<key>NSMenuItem</key>
			<dict>
				<key>default</key>
				<string>Send with Bridge</string>
			</dict>
			<key>NSMessage</key>
			<string>runWorkflowAsService</string>
			<key>NSSendFileTypes</key>
			<array>
				<string>public.item</string>
			</array>
		</dict>
	</array>
</dict>
</plist>
`

	documentWflow := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>AMApplicationBuild</key>
	<string>523</string>
	<key>AMApplicationVersion</key>
	<string>2.10</string>
	<key>AMDocumentVersion</key>
	<string>2</string>
	<key>actions</key>
	<array>
		<dict>
			<key>action</key>
			<dict>
				<key>AMAccepts</key>
				<dict>
					<key>Container</key>
					<string>List</string>
					<key>Optional</key>
					<true/>
					<key>Types</key>
					<array>
						<string>com.apple.cocoa.path</string>
					</array>
				</dict>
				<key>AMActionVersion</key>
				<string>2.0.3</string>
				<key>AMApplication</key>
				<array>
					<string>Automator</string>
				</array>
				<key>AMParameterProperties</key>
				<dict>
					<key>COMMAND_STRING</key>
					<dict/>
					<key>CheckedForUserDefaultShell</key>
					<dict/>
					<key>inputMethod</key>
					<dict/>
					<key>shell</key>
					<dict/>
					<key>source</key>
					<dict/>
				</dict>
				<key>AMProvides</key>
				<dict>
					<key>Container</key>
					<string>List</string>
					<key>Types</key>
					<array>
						<string>com.apple.cocoa.string</string>
					</array>
				</dict>
				<key>ActionBundlePath</key>
				<string>/System/Library/Automator/Run Shell Script.action</string>
				<key>ActionName</key>
				<string>Run Shell Script</string>
				<key>ActionParameters</key>
				<dict>
					<key>COMMAND_STRING</key>
					<string>` + escapedScript + `</string>
					<key>CheckedForUserDefaultShell</key>
					<true/>
					<key>inputMethod</key>
					<integer>1</integer>
					<key>shell</key>
					<string>/bin/sh</string>
					<key>source</key>
					<string></string>
				</dict>
				<key>BundleIdentifier</key>
				<string>com.apple.RunShellScript</string>
				<key>CFBundleVersion</key>
				<string>2.0.3</string>
				<key>CanShowSelectedItemsWhenRun</key>
				<false/>
				<key>CanShowWhenRun</key>
				<true/>
				<key>Category</key>
				<array>
					<string>AMCategoryUtilities</string>
				</array>
				<key>Class Name</key>
				<string>RunShellScriptAction</string>
				<key>InputUUID</key>
				<string>E8C217B3-3E40-4A93-95D9-1895E80B90C1</string>
				<key>Keywords</key>
				<array>
					<string>Shell</string>
					<string>Script</string>
				</array>
				<key>OutputUUID</key>
				<string>94D718A0-7F0A-4940-87B9-838AA8A2D50E</string>
				<key>UUID</key>
				<string>6A979545-D895-4F96-B1E7-D9C12F12E9C7</string>
				<key>UnlocalizedApplications</key>
				<array>
					<string>Automator</string>
				</array>
			</dict>
			<key>isViewVisible</key>
			<integer>1</integer>
		</dict>
	</array>
	<key>connectors</key>
	<dict/>
	<key>workflowMetaData</key>
	<dict>
		<key>applicationBundleIDsByPath</key>
		<dict/>
		<key>applicationPaths</key>
		<array/>
		<key>inputTypeIdentifier</key>
		<string>com.apple.Automator.fileSystemObject</string>
		<key>outputTypeIdentifier</key>
		<string>com.apple.Automator.nothing</string>
		<key>presentationMode</key>
		<integer>15</integer>
		<key>processesInput</key>
		<false/>
		<key>serviceInputTypeIdentifier</key>
		<string>com.apple.Automator.fileSystemObject</string>
		<key>serviceOutputTypeIdentifier</key>
		<string>com.apple.Automator.nothing</string>
		<key>serviceProcessesInput</key>
		<false/>
		<key>systemImageName</key>
		<string>NSActionTemplate</string>
		<key>useAutomaticInputType</key>
		<false/>
		<key>workflowTypeIdentifier</key>
		<string>com.apple.Automator.servicesMenu</string>
	</dict>
</dict>
</plist>
`

	if err := os.WriteFile(filepath.Join(contentsDir, "Info.plist"), []byte(infoPlist), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(contentsDir, "document.wflow"), []byte(documentWflow), 0o644); err != nil {
		return err
	}
	_ = exec.Command("/System/Library/CoreServices/pbs", "-flush").Run()
	return nil
}

func uninstallShellIntegration() error {
	dir, err := macWorkflowDir()
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	_ = exec.Command("/System/Library/CoreServices/pbs", "-flush").Run()
	return nil
}
