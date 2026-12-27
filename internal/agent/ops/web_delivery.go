package ops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func noPHPRuntime(p SitePlan) bool {
	for _, path := range []string{p.PHPFPMConfig, p.PHPFPMConfig + ".suspended", p.PHPServiceUnit, p.PHPFPMSocket} {
		if path == "" {
			continue
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return false
		}
	}
	return true
}

// Non-web names get an explicit sink so nginx cannot serve a neighbour's site.
// A redirect has its own HTTP-01 webroot, certificate and suspension state.
func renderWebDelivery(p SitePlan, cert, key string, redirect bool) string {
	d := p.Limits.Delivery
	names := nginxServerNames(p)
	listen := "    listen 80;\n    listen [::]:80;\n"
	prefix := ""
	acme := renderNginxACMEChallenge(p)
	if cert != "" && key != "" && !d.NoWebsite() {
		if redirect {
			prefix = fmt.Sprintf("server {\n%s    server_name %s;\n%s\n    location / { return 301 https://$host$request_uri; }\n}\n", listen, names, acme)
			listen = ""
		}
		listen += fmt.Sprintf("    listen 443 ssl;\n    listen [::]:443 ssl;\n    ssl_certificate %s;\n    ssl_certificate_key %s;\n", cert, key)
	}
	body := "    location / { return 404; }"
	if d.NoWebsite() {
		acme = ""
	} else if d.Redirect() {
		body = "    location / { return 301 https://" + d.Target + "$request_uri; }"
	} else if d.Mode == "static" || d.Mode == "spa" {
		fallback := "=404"
		if d.Mode == "spa" {
			fallback = "/index.html =404"
		}
		body = fmt.Sprintf(`    index index.html;
    disable_symlinks on;
    location ~* \.(?:php[0-9]*|phtml|phar|phps|inc)(?:[./~]|$) { return 404; }
    location / {
%s
        try_files $uri $uri/ %s;
    }`, renderNginxLocationControls(p), fallback)
	}
	controls := ""
	if !d.NoWebsite() && !d.Redirect() {
		controls = renderNginxServerControls(p)
	}
	return prefix + fmt.Sprintf("server {\n    # delivery %s\n%s    server_name %s;\n    root %s;\n    access_log %s;\n    error_log %s;\n%s\n%s\n%s\n}\n", d.Mode, listen, names, p.Docroot, p.NginxAccessLog, p.NginxErrorLog, controls, acme, body)
}

// Seed only a new, active document root. Reapplying a plan must respect a
// tenant who has replaced or deliberately removed the initial page.
func ensureWebRoot(root, path string, mode os.FileMode, delivery string, active bool) error {
	if !active || (delivery != "static" && delivery != "spa") {
		return ensureManagedDirectory(root, path, mode)
	}
	_, before := os.Lstat(path)
	if err := ensureManagedDirectory(root, path, mode); err != nil {
		return err
	}
	if !errors.Is(before, os.ErrNotExist) {
		return before
	}
	const page = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Website ready</title></head>
<body><main><h1>Website ready</h1><p>The site owner can now publish their website by replacing this index.html file.</p></main></body>
</html>
`
	err := writeExclusiveRegularFile(filepath.Join(path, "index.html"), []byte(page), 0640)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	return err
}
