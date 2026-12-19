// Fixture for a private, systemd-activated HTTP server. No TCP fallback.
import http from 'node:http';
const release = process.env.NAKPANEL_RELEASE_ID;
if (process.getuid() === 0 || !/^[1-9][0-9]*$/.test(release ?? '')) process.exit(1);
const server = http.createServer((request, response) => {
  const ok = request.method === 'GET' && request.url === '/healthz';
  response.writeHead(ok ? 200 : 404, {'Content-Type': 'text/plain'});
  response.end(ok ? 'ok ' + release + '\n' : 'not found\n');
});
server.listen({fd: 3});
