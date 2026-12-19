set -euo pipefail
test "$(cat /etc/nakpanel-qualification-owner)" = "$1"
source "/var/lib/nakpanel-qualification/$1/source/deploy/install/platform.sh"
nakpanel_load_platform
script="$(mktemp --suffix=.php /var/tmp/candidate.XXXXXXXX)"
trap 'rm -f "$script"' EXIT
cat >"$script" <<'PHP'
<?php
foreach (['bcmath','curl','dom','exif','fileinfo','gd','imagick','intl','mbstring','mysqli',
          'openssl','redis','SimpleXML','soap','xml','zip','Zend OPcache','apcu'] as $name) {
    if (!extension_loaded($name)) { exit("Missing ".$name); }
}
echo PHP_MAJOR_VERSION.'.'.PHP_MINOR_VERSION.' '.PHP_SAPI." ready\n";
PHP
chmod 0644 "$script"
for minor in 8.3 8.4 8.5 8.6; do
    for attempt in {1..30}; do
        if systemctl is-active --quiet "php$minor-fpm" && [[ -S "/run/php/php$minor-fpm.sock" ]]; then
            break
        fi
        if systemctl is-failed --quiet "php$minor-fpm"; then
            echo "PHP $minor FPM failed" >&2
            exit 1
        fi
        sleep 1
    done
    systemctl is-active "php$minor-fpm"
    php"$minor" "$script" | grep -Fx "$minor cli ready"
    SCRIPT_FILENAME="$script" REQUEST_METHOD=GET cgi-fcgi -bind -connect "/run/php/php$minor-fpm.sock" | grep -Fx "$minor fpm-fcgi ready"
done
