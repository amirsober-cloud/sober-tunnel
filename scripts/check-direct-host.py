#!/usr/bin/env python3
"""Read-only local prerequisites for a Direct L3 tunnel.

No sockets, TUN ioctls, network probes, configuration changes or address
enumeration. This is intentionally not an Internet path-capability test.
"""
import argparse
import json
import os
import platform
import stat
from pathlib import Path

CAP_NET_ADMIN = 12
CAP_NET_RAW = 13
TUN = Path("/dev/net/tun")
PROC_STATUS = Path("/proc/self/status")


def effective_caps(status):
    for line in status.splitlines():
        if line.startswith("CapEff:"):
            try:
                value = int(line.partition(":")[2].strip(), 16)
                return value if value >= 0 else None
            except ValueError:
                return None
    return None


def capability(mask, bit):
    if mask is None:
        return "unknown"
    return "present" if mask & (1 << bit) else "missing"


def inspect_caps():
    try:
        return effective_caps(PROC_STATUS.read_text(encoding="ascii"))
    except (OSError, UnicodeError):
        return None


def inspect_tun():
    """Check device metadata and access without opening it or loading modules."""
    try:
        info = TUN.stat()
    except FileNotFoundError:
        return "missing"
    except OSError:
        return "unknown"
    if not stat.S_ISCHR(info.st_mode):
        return "not_character_device"
    try:
        return "accessible" if os.access(TUN, os.R_OK | os.W_OK, effective_ids=True) else "access_denied"
    except (OSError, NotImplementedError):
        return "unknown"


def report():
    system = platform.system()
    result = {
        "os": system,
        "architecture": platform.machine(),
        "kernel": platform.release(),
        "cap_net_admin": "unknown",
        "cap_net_raw": "unknown",
        "tun_device": "unknown",
        "local_status": "unsupported",
        "provider_authorization": "not_checked",
        "end_to_end_path": "not_tested",
        "runtime_service_permissions": "not_checked",
        "traffic_sent": False,
    }
    if system != "Linux":
        return result
    caps = inspect_caps()
    admin = result["cap_net_admin"] = capability(caps, CAP_NET_ADMIN)
    raw = result["cap_net_raw"] = capability(caps, CAP_NET_RAW)
    tun = result["tun_device"] = inspect_tun()
    if admin == "missing" or raw == "missing" or tun in {
        "missing", "not_character_device", "access_denied"
    }:
        result["local_status"] = "prerequisite_missing"
    elif "unknown" in (admin, raw, tun):
        result["local_status"] = "inconclusive"
    else:
        result["local_status"] = "prerequisites_present"
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--json", action="store_true", help="machine-readable report")
    args = parser.parse_args()
    result = report()
    if args.json:
        print(json.dumps(result, indent=2, sort_keys=True))
    else:
        for key, value in result.items():
            print(f"{key}: {value}")
        print("Local prerequisites only; no provider or path verdict.")
    return {"prerequisites_present": 0, "prerequisite_missing": 2}.get(result["local_status"], 3)


if __name__ == "__main__":
    raise SystemExit(main())
