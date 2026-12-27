const fs = require('node:fs');
// The core script and the area scripts it serves, in the order a page that used
// every area would run them. Tests find code here by name, so they do not
// depend on which file an area lives in.
const areas = ['app', 'reauth', 'files', 'php-app', 'dns', 'site-setup', 'site-create', 'server', 'server-security',
 'server-backups', 'server-mail', 'databases', 'plans', 'site-settings', 'home'];
exports.source = areas.map(name => fs.readFileSync(`${__dirname}/static/${name}.js`, 'utf8')).join('\n;\n');
// code returns the named functions, ready to run on their own.
exports.code = (...names) => names.map(name => {
 const found = exports.source.match(new RegExp(`^  (?:async )?function ${name}\\([^]*?\\n  }$`, 'm'));
 if (!found) throw new Error(`No script defines ${name}`);
 return found[0] + '\n';
}).join('');
