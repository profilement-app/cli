package scan

import (
	"regexp"
	"sort"
	"strings"
)

// scriptCommands are programs a shell script, justfile or Makefile runs, by the command's word ("docker run …",
// "sudo kubectl apply …"): a tool that manages containers with Bash names Docker in no Dockerfile.
var scriptCommands = map[string]string{
	"docker": "Docker", "docker-compose": "Docker Compose", "docker compose": "Docker Compose", "podman": "Podman",
	"kubectl": "Kubernetes", "helm": "Helm", "terraform": "Terraform", "ansible-playbook": "Ansible", "aws": "AWS CLI",
	"gcloud": "Google Cloud CLI", "az": "Azure CLI", "rsync": "rsync", "mysqldump": "MySQL", "mysql": "MySQL",
	"psql": "PostgreSQL", "pg_dump": "PostgreSQL", "redis-cli": "Redis", "nginx": "nginx", "systemctl": "systemd",
	"crontab": "Cron", "openssl": "OpenSSL", "jq": "jq", "rclone": "rclone", "certbot": "Certbot", "ssh": "SSH",
	"scp": "SSH",
}

// commandPattern finds a word of scriptCommands where a command starts: at a line's start, after ; & | ( { $( or
// after sudo, exec, then, do, else, time, xargs. A word inside a string or an echo's text is no command.
var commandPattern = func() *regexp.Regexp {
	words := sortedKeys(scriptCommands)
	// The longer first, so "docker compose" wins over "docker".
	sort.SliceStable(words, func(i, j int) bool { return len(words[i]) > len(words[j]) })

	for i, word := range words {
		words[i] = regexp.QuoteMeta(word)
	}

	// A Makefile's recipe line may start with @ or -.
	return regexp.MustCompile(`(?m)(?:^[ \t]*[@-]?|[;&|({][ \t]*|\$\([ \t]*|\b(?:sudo|exec|then|do|else|time|xargs)[ \t]+)(` +
		strings.Join(words, "|") + `)(?:[ \t]|$)`)
}()

// isShellScript says a file is a shell script by its ending.
func isShellScript(lower string) bool {
	return strings.HasSuffix(lower, ".sh") || strings.HasSuffix(lower, ".bash")
}

// scriptTools are the programs a script runs and what it installs with Cosyses. dev marks them as development tools (a justfile's or Makefile's).
func scriptTools(path, relative string, dev bool) []Term {
	var lines []string

	for _, line := range strings.Split(readFile(path), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			lines = append(lines, line)
		}
	}

	code := strings.Join(lines, "\n")
	seen := map[string]bool{}
	var terms []Term

	for _, match := range commandPattern.FindAllStringSubmatch(code, -1) {
		name := scriptCommands[match[1]]

		if !seen[name] {
			seen[name] = true
			terms = append(terms, Term{Name: name, File: relative, Dev: dev})
		}
	}

	// A container's setup script installs its software with Cosyses ("cosyses Python 3.14").
	return append(terms, cosysesCalls(code, relative, dev)...)
}
