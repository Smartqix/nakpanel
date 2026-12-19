# External HTTPS monitor

Run on a separate host with Python 3.10 or newer and a trusted system CA store. Use a private working directory and a separate history file per target.

    python3 check.py https://panel.example.com:7443/healthz --expect version= --history panel.jsonl
    python3 check.py https://www.example.com/ --history website.jsonl

Schedule every minute using a monitoring service with a 30-second process deadline. Alert the operator on two consecutive nonzero exits, on missing check-ins or on sustained latency. Only the last 1,440 samples are retained. History contains timestamps, success, response time and status or exception class. Cross-origin redirects fail. Point the probe at the final HTTPS address. This monitor needs no panel credentials.
