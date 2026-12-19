# External HTTPS monitor

Run on a separate host with Python 3.10 or newer and a trusted system CA store. Use a private working directory and a separate history file per target.

    python3 check.py https://panel.example.com:7443/healthz --expect version= --history panel.jsonl
    python3 check.py https://www.example.com/ --history website.jsonl

Schedule every minute using a monitoring service with a 30-second process deadline. Alert the operator on two consecutive nonzero exits, on missing check-ins or on sustained latency. Only the last 1,440 samples are retained. History contains timestamps, success, response time and status or exception class. Cross-origin redirects fail. Point the probe at the final HTTPS address. This monitor needs no panel credentials.

## Optional downtime and recovery notifications

Create a private file owned by the monitoring user with mode 0600 containing your HTTPS webhook URL. It may contain an access token in its path or query. Keep it outside logs, shell arguments, history files and source control. Enable alerts with

    python3 -IB check.py https://panel.example.com:7443/healthz --expect version= \
        --history panel.jsonl --webhook-file /private/path/monitor.url

The receiver must accept an HTTPS JSON POST and return a 2xx status. Redirects fail. A notification follows the second consecutive failure, then one recovery notification follows the next successful probe. Each includes text, event (down or recovered), host, utc, ms and optional status or error class. No target path, response body or webhook secret is included. Failed delivery exits 3 and is retried on subsequent probes while the same condition holds. Exit 2 means the probe failed. Exit 0 means the probe passed. Use one non-overlapping writer per history file. Use a separate heartbeat monitor to detect a stopped scheduler or monitoring host.
