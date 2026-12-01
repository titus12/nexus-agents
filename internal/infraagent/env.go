package infraagent

import "strings"

// envAllowlist names the only variables a model-chosen command may inherit. Credentials,
// API keys and tokens are never on it, so a command cannot read them from its environment.
var envAllowlist = map[string]bool{
	"PATH": true, "PATHEXT": true, "SYSTEMROOT": true, "SYSTEMDRIVE": true, "COMSPEC": true, "WINDIR": true,
	"TEMP": true, "TMP": true, "TMPDIR": true, "USERPROFILE": true, "HOME": true, "HOMEDRIVE": true, "HOMEPATH": true,
	"APPDATA": true, "LOCALAPPDATA": true, "PROGRAMDATA": true, "PROGRAMFILES": true, "PROGRAMFILES(X86)": true,
	"PROGRAMW6432": true, "COMMONPROGRAMFILES": true, "USERNAME": true, "USER": true, "LOGNAME": true,
	"LANG": true, "LC_ALL": true, "LC_CTYPE": true, "TERM": true, "SHELL": true, "NUMBER_OF_PROCESSORS": true,
	"PROCESSOR_ARCHITECTURE": true, "OS": true,
	"HTTP_PROXY": true, "HTTPS_PROXY": true, "NO_PROXY": true, "ALL_PROXY": true,
	"SSL_CERT_FILE": true, "SSL_CERT_DIR": true, "REQUESTS_CA_BUNDLE": true, "NODE_EXTRA_CA_CERTS": true,
	"XDG_CONFIG_HOME": true, "XDG_DATA_HOME": true, "XDG_CACHE_HOME": true,
}

// forcedEnv keeps tools from stopping to ask questions nobody can answer.
var forcedEnv = []string{
	"GIT_TERMINAL_PROMPT=0", "PIP_DISABLE_PIP_VERSION_CHECK=1", "PIP_NO_INPUT=1", "CI=1", "npm_config_yes=true",
}

// ScrubbedEnv returns only allowlisted variables from environ plus a few non-interactive
// defaults. Names compare case-insensitively on Windows, where the environment is.
func ScrubbedEnv(environ []string, windows bool) []string {
	result := make([]string, 0, len(environ)/2+len(forcedEnv))
	for _, entry := range environ {
		name, _, found := strings.Cut(entry, "=")
		if !found || name == "" {
			continue
		}
		key := name
		if windows {
			key = strings.ToUpper(name)
		}
		if envAllowlist[key] {
			result = append(result, entry)
		}
	}
	return append(result, forcedEnv...)
}
