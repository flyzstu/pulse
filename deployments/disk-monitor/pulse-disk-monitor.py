#!/usr/bin/env python3
"""Disk health monitor -> Bark alerts.

Same Bark channel as traefik-log-checker (server + device_key copied from
its configmap).

Resident sampler (60s tick) watching the etcd/root disk and data disk:
  1. IO pressure  (/proc/pressure/io, PSI full avg60)   >50% warn, >80% critical
  2. Per-disk await (diskstats deltas)                  await>200ms -> warn, >500ms -> critical
  3. NVMe errors (kernel log nvme timeout/abort lines)  count increase -> critical
  4. Filesystem usage                                   >85% -> warn

State machine per rule: escalate after 2 consecutive breaches (anti-flap),
recover after 2 consecutive clean ticks. Alerts on level CHANGE only.

Env (from /etc/pulse-disk-monitor.env):
  BARK_SERVER         default https://api.day.app
  BARK_DEVICE_KEY     device key (required for real pushes; empty = dry-run)
  MONITOR_DISKS       default "nvme0n1,nvme1n1"
  MONITOR_FS          default "/,/mnt/docker"
  MONITOR_INTERVAL    default 60
"""

import json
import os
import re
import subprocess
import sys
import time
import urllib.request

BARK_SERVER = os.environ.get("BARK_SERVER", "https://api.day.app")
BARK_DEVICE_KEY = os.environ.get("BARK_DEVICE_KEY", "")
DISKS = [d for d in os.environ.get("MONITOR_DISKS", "nvme0n1,nvme1n1").split(",") if d]
FSES = [f for f in os.environ.get("MONITOR_FS", "/,/mnt/docker").split(",") if f]
INTERVAL = max(30, int(os.environ.get("MONITOR_INTERVAL", "60")))
BURST = 2  # consecutive ticks to change state

# Bark level mapping: warning -> active, critical -> timeSensitive, recovery -> passive
BARK_LEVEL = {"warning": "active", "critical": "timeSensitive", "recovery": "passive"}

# diskstats 0-based indices
IDX_READS, IDX_MS_READ, IDX_WRITES, IDX_MS_WRITE, IDX_IO_TICKS = 3, 6, 7, 9, 12


def log(msg):
    print(f"{time.strftime('%F %T')} {msg}", flush=True)


def bark_send(title, body, level):
    if not BARK_DEVICE_KEY:
        log(f"[dry] {level} {title}: {body}")
        return
    req = urllib.request.Request(
        f"{BARK_SERVER}/push",
        data=json.dumps({"device_key": BARK_DEVICE_KEY, "title": title,
                         "body": body, "level": BARK_LEVEL.get(level, "active"),
                         "group": "disk-monitor"}).encode(),
        headers={"Content-Type": "application/json; charset=utf-8"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=10) as r:
            log(f"[sent] {title} -> {r.status}")
    except Exception as e:  # noqa: BLE001 - alert failure must not kill the loop
        log(f"[error] bark send: {e}")


def read_psi():
    try:
        with open("/proc/pressure/io") as f:
            m = re.search(r"full .*avg60=([\d.]+)", f.read())
            return float(m.group(1)) if m else 0.0
    except OSError:
        return 0.0


def read_diskstats():
    out = {}
    try:
        with open("/proc/diskstats") as f:
            for line in f:
                f2 = line.split()
                if f2[2] in DISKS:
                    out[f2[2]] = tuple(int(f2[i]) for i in
                                       (IDX_READS, IDX_MS_READ, IDX_WRITES,
                                        IDX_MS_WRITE, IDX_IO_TICKS))
    except OSError:
        pass
    return out


def await_ms(prev, cur):
    """{disk: avg await in ms} between snapshots."""
    out = {}
    for d in DISKS:
        if d not in prev or d not in cur:
            continue
        ios = (cur[d][0] - prev[d][0]) + (cur[d][2] - prev[d][2])
        ms = (cur[d][1] - prev[d][1]) + (cur[d][3] - prev[d][3])
        out[d] = ms / ios if ios > 0 else 0.0
    return out


def read_fs_usage():
    out = {}
    for fs in FSES:
        try:
            st = os.statvfs(fs)
            total = st.f_blocks * st.f_frsize
            free = st.f_bavail * st.f_frsize
            if total > 0:
                out[fs] = 100.0 * (total - free) / total
        except OSError:
            pass
    return out


def read_nvme_errors():
    try:
        r = subprocess.run(["dmesg"], capture_output=True, text=True, timeout=15)
        return sum(1 for l in r.stdout.splitlines()
                   if "nvme" in l and ("timeout" in l or "Abort" in l))
    except Exception:  # noqa: BLE001
        return None


def main():
    if not BARK_DEVICE_KEY:
        log("warning: BARK_DEVICE_KEY empty -> dry-run mode, alerts only logged")
    # state per rule: {"level": 0/1/2, "breach": n, "clean": n, "detail": str}
    state = {}
    prev = read_diskstats()
    prev_errs = read_nvme_errors() or 0

    def evaluate(key, level, detail):
        s = state.setdefault(key, {"level": 0, "breach": 0, "clean": BURST, "detail": ""})
        if level == s["level"]:
            s["breach"], s["clean"] = 0, 0 if level > 0 else BURST
            return
        if level > s["level"]:
            s["breach"] += 1
            s["clean"] = 0
            s["detail"] = detail
            if s["breach"] >= BURST:
                s["level"], s["breach"] = level, 0
                label = "critical" if level == 2 else "warning"
                bark_send(f"[disk] {key} {label}", detail, label)
        else:  # improvement
            s["clean"] += 1
            s["breach"] = 0
            if s["clean"] >= BURST:
                s["level"], s["clean"] = level, 0
                if s["level"] == 0:
                    bark_send(f"[disk] {key} recovered", detail, "recovery")

    while True:
        time.sleep(INTERVAL)
        psi = read_psi()
        evaluate("io-psi", 2 if psi > 80 else (1 if psi > 50 else 0),
                 f"PSI io full avg60={psi:.0f}%")

        cur = read_diskstats()
        for d, a in await_ms(prev, cur).items():
            evaluate(f"await-{d}", 2 if a > 500 else (1 if a > 200 else 0),
                     f"{d} await={a:.0f}ms")
        prev = cur

        for fs, pct in read_fs_usage().items():
            evaluate(f"fs-{fs}", 1 if pct > 85 else 0, f"{fs} used={pct:.0f}%")

        errs = read_nvme_errors()
        if errs is not None and errs > prev_errs:
            evaluate("nvme-errors", 2, f"kernel log nvme errors {prev_errs} -> {errs}")
            prev_errs = errs


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        sys.exit(0)
