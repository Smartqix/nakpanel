package ops

import "io/fs"

// Only distro-supplied files and fixed rules may appear here. Do not load
// modsecurity.conf with its audit body collection or detection-only defaults.
// nginx -t remains the final activation gate for each generated virtual host.
const nginxWAF = `    modsecurity on;
    modsecurity_rules '
        SecRuleEngine On
        SecAuditEngine Off
        SecResponseBodyAccess Off
        SecRequestBodyAccess On
        SecRequestBodyLimit 13107200
        SecRequestBodyNoFilesLimit 1048576
        SecRequestBodyLimitAction Reject
        SecRequestBodyJsonDepthLimit 64
        SecRule REQUEST_HEADERS:Content-Type "^application/(?:[a-z0-9.+-]+[+])?json" "id:200001,phase:1,t:none,t:lowercase,pass,nolog,ctl:requestBodyProcessor=JSON"
        SecRule REQBODY_ERROR "!@eq 0" "id:200002,phase:2,t:none,deny,status:400,nolog"
        SecRule MULTIPART_STRICT_ERROR "!@eq 0" "id:200003,phase:2,t:none,deny,status:400,nolog"
        Include /etc/modsecurity/crs/crs-setup.conf
        Include /usr/share/modsecurity-crs/rules/*.conf
    ';`

func wafInstalled(stat func(string) (fs.FileInfo, error)) bool {
	for _, path := range []string{
		"/etc/nginx/modules-enabled/50-mod-http-modsecurity.conf",
		"/usr/lib/nginx/modules/ngx_http_modsecurity_module.so",
		"/etc/modsecurity/crs/crs-setup.conf",
		"/usr/share/modsecurity-crs/rules/REQUEST-949-BLOCKING-EVALUATION.conf",
		"/usr/share/modsecurity-crs/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf",
		"/usr/share/modsecurity-crs/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf",
	} {
		info, err := stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Mode().Perm()&0022 != 0 {
			return false
		}
	}
	return true
}
