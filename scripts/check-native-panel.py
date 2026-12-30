#!/usr/bin/env python3
"""Run ONLY in a disposable Linux container; uses /etc and /usr/local/bin.

Copy build/sober-tunnel and build/sober-tunnel-mimic to /usr/local/bin first.
The systemctl stub starts real tunnel processes without a systemd daemon.
"""
import http.cookiejar
import base64
import json
import os
from pathlib import Path
import re
import secrets
import signal
import socket
import struct
import subprocess
import sys
import time
import urllib.parse
import urllib.request


def systemctl():
    args = sys.argv[2:]
    if args[0] == "daemon-reload":
        return
    unit = args[-1]
    # Permit only the explicitly named disposable reverse browser fixture.
    reverse = unit == "sober-tunnel-browser-wss.service"
    if not reverse and not re.fullmatch(r"sober-mimic-[A-Za-z0-9_-]+\.service", unit):
        raise SystemExit(1)
    state = Path("/tmp/sober-service-state")
    state.mkdir(exist_ok=True)
    pidfile = state / unit
    pid = int(pidfile.read_text()) if pidfile.exists() else None
    active = False
    if pid:
        try:
            os.kill(pid, 0)
            active = True
            if reverse:
                # The detached fixture may have exited but still be a zombie
                # in a container without an init reaper. It is not active.
                try:
                    active = Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()[0] != "Z"
                except FileNotFoundError:
                    active = False
        except ProcessLookupError:
            pass
    if args[0] == "is-active":
        print("active" if active else "inactive")
        raise SystemExit(0 if active else 3)
    if args[0] in ("disable", "restart", "stop") and active:
        os.kill(pid, signal.SIGTERM)
        time.sleep(0.3)
        active = False
    if args[0] in ("enable", "restart") and not active:
        name = unit[len("sober-mimic-"):-len(".service")]
        command = (["/usr/local/bin/sober-tunnel", "-c", "/etc/sober-tunnel/browser-wss.toml"]
                   if reverse else
                   ["/usr/local/bin/sober-tunnel-mimic", "--foreground", "--config",
                    "/etc/sober-tunnel/mimic/" + name + ".json"])
        with (state / (unit + ".log")).open("ab") as output:
            process = subprocess.Popen(
                command,
                stdin=subprocess.DEVNULL, stdout=output, stderr=output,
                start_new_session=True)
        pidfile.write_text(str(process.pid))


def main():
    if not Path("/.dockerenv").exists():
        raise SystemExit("This test must run in a disposable Docker container")
    for command in (["update", "--file", "/tmp/no-such-helper"], ["uninstall", "--yes"]):
        refused = subprocess.run(["/usr/local/bin/sober-tunnel-mimic", *command], text=True, capture_output=True)
        assert refused.returncode != 0 and "combined installation" in refused.stdout + refused.stderr
        assert Path("/usr/local/bin/sober-tunnel-mimic").exists(), "standalone maintenance removed the shared helper"
    script = str(Path(__file__).resolve())
    stub = Path("/usr/local/bin/systemctl")
    stub.write_text("#!/bin/sh\nexec python3 " + script + " --systemctl \"$@\"\n")
    stub.chmod(0o755)
    # A read-only fixture in this disposable container. Any unexpected
    # Fail2Ban operation fails; the counter proves the panel does not poll.
    f2b_calls = Path("/tmp/sober-fail2ban-calls")
    f2b_calls.write_text("")
    f2b = Path("/usr/local/bin/fail2ban-client")
    f2b.write_text("""#!/bin/sh
printf '%s\\n' "$*" >> /tmp/sober-fail2ban-calls
[ "$*" = '-i status' ] || exit 7
printf 'Status\\nJail list: sshd, pasarguard\\n'
while IFS= read -r line; do
  printf 'fail2ban> '
  case "$line" in
    'status sshd') printf 'Status for the jail: sshd\\nCurrently banned: 2\\nTotal banned: 12\\nBanned IP list: 192.0.2.34 2001:db8::123\\n' ;;
    'status pasarguard') printf 'Status for the jail: pasarguard\\nCurrently banned: 0\\nTotal banned: 2\\nBanned IP list:\\n' ;;
    'status sober-tunnel') : ;;
    exit) exit 0 ;;
    *) exit 7 ;;
  esac
done
exit 7
""")
    f2b.chmod(0o755)
    config_dir = Path("/etc/sober-tunnel")
    config_dir.mkdir(mode=0o700, exist_ok=True)
    password = secrets.token_hex(24)
    prefix = secrets.token_hex(12)
    panel_config = config_dir / "webui.json"
    panel_config.write_text(json.dumps({"port": 17778, "password": password,
                                        "base_path": prefix, "https": False}))
    panel_config.chmod(0o600)
    origin = "http://127.0.0.1:17778"
    base = origin + "/" + prefix + "/"
    jar = http.cookiejar.CookieJar()
    client = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))

    def api(payload):
        request = urllib.request.Request(base + "api/mimic", json.dumps(payload).encode(),
                                         {"Content-Type": "application/json", "Origin": origin})
        with client.open(request, timeout=30) as response:
            return json.load(response)

    def diagnostic(command):
        job = api({"name": "test-hub", "action": "diagnose", "command": command,
                   "flags": {"node": "exit", **({"seconds": "1"} if command == "speedtest" else {})}})
        for _ in range(160):
            result = api({"name": "test-hub", "action": "job", "job_id": job["id"]})
            if result["done"]:
                assert not result.get("error"), result.get("error")
                return result["output"]
            time.sleep(0.25)
        raise AssertionError("diagnostic did not finish")

    with Path("/tmp/sober-panel-check.log").open("wb") as output:
        panel = subprocess.Popen(["/usr/local/bin/sober-tunnel", "--webui"], stdout=output, stderr=output)
    try:
        for _ in range(100):
            try:
                client.open(base + "login", timeout=1).close()
                break
            except OSError:
                time.sleep(0.2)
        request = urllib.request.Request(base + "login", urllib.parse.urlencode({"password": password}).encode(),
                                         {"Origin": origin})
        client.open(request, timeout=10).close()
        exit_preview = api({"action": "prepare", "name": "test-exit", "command": "setup-foreign",
                            "flags": {"mimics": "tls", "tls-port": "18443", "http-decoy-port": "0",
                                      "public-ip": "127.0.0.1"}})
        assert not (config_dir / "mimic/test-exit.json").exists(), "preview changed live config"
        api({"action": "save", "name": "test-exit", "config": exit_preview["config"]})
        pairing = api({"action": "prepare", "name": "test-exit", "command": "pairing",
                       "flags": {"public-ip": "127.0.0.1"}})["output"].strip()
        hub_flags = {"alias": "exit", "socks-port": "11081", "token": pairing, "resume": "true"}
        if os.environ.get("SOBER_TEST_TUN") == "1":
            hub_flags.update({"tun": "true", "dns": "true", "tun-name": "sobertest0", "tun-addr": "10.200.20.1/24"})
        hub_preview = api({"action": "prepare", "name": "test-hub", "command": "setup-iran", "flags": hub_flags})
        api({"action": "save", "name": "test-hub", "config": hub_preview["config"]})
        for name in ("test-exit", "test-hub"):
            checks = api({"action": "preflight", "name": name})
            assert all(check["ok"] for check in checks), checks
            api({"action": "start", "name": name})
        time.sleep(1)
        probe = diagnostic("probe")
        assert "OK" in probe and "FAIL" not in probe, probe
        speed = diagnostic("speedtest")
        assert "download" in speed and "upload" in speed and "FAILED" not in speed, speed
        rpc_request = base64.b64encode(json.dumps({"op": "mimic", "body": {"name": "test-hub", "action": "diagnose",
                                                  "command": "probe", "flags": {"node": "exit"}}}).encode()).decode() + "\n"
        rpc = subprocess.run(["/usr/local/bin/sober-tunnel", "node", "exec", "-"],
                             input=rpc_request,
                             text=True, capture_output=True, check=True, timeout=15)
        reply = json.loads(base64.b64decode(rpc.stdout.strip().splitlines()[-1]))
        assert reply["ok"], reply.get("err")
        for _ in range(100):
            result = api({"action": "job", "name": "test-hub", "job_id": reply["body"]["id"]})
            if result["done"]:
                assert not result.get("error") and "OK" in result["output"], "worker failed after node RPC exited"
                break
            time.sleep(0.2)
        else:
            raise AssertionError("detached RPC diagnostic did not complete")
        integrations = api({"action": "integration", "name": "test-hub"})
        assert integrations[0]["address"] == "127.0.0.1" and integrations[0]["port"] == 11081
        code = subprocess.check_output(["curl", "-fsS", "--max-time", "30", "--socks5-hostname",
                                        "127.0.0.1:11081", "https://example.com", "-o", "/dev/null",
                                        "-w", "%{http_code}"], text=True)
        assert code == "200", code
        for _ in range(20):
            with client.open(base + "api/stats", timeout=15) as response:
                stats = json.load(response)
            traffic = stats.get("camouflage", {})
            if traffic.get("sent", 0) > 0 and traffic.get("received", 0) > 0:
                assert stats["totalSentBytes"] >= traffic["sent"]
                assert stats["totalRecvBytes"] >= traffic["received"]
                print("CAMOUFLAGE_TOTALS_OK: authenticated TLS traffic included in Overview sent/received totals")
                break
            time.sleep(0.5)
        else:
            raise AssertionError("TLS tunnel traffic missing from Overview")
        if os.environ.get("SOBER_TEST_TUN") == "1":
            # Only this disposable container's net namespace is modified.
            query_id = secrets.randbelow(65536)
            question = b"\x07example\x03com\x00" + struct.pack("!HH", 1, 1)
            query = struct.pack("!HHHHHH", query_id, 0x0100, 1, 0, 0, 0) + question
            with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as dns:
                dns.settimeout(15)
                dns.sendto(query, ("10.200.20.1", 53))
                response = dns.recv(4096)
            ident, flags, questions, answers, _, _ = struct.unpack("!HHHHHH", response[:12])
            assert ident == query_id and flags & 15 == 0 and answers > 0, "TUN DNS query failed"

            def skip_name(offset):
                while response[offset]:
                    if response[offset] & 0xC0 == 0xC0:
                        return offset + 2
                    offset += 1 + response[offset]
                return offset + 1

            offset = 12
            for _ in range(questions):
                offset = skip_name(offset) + 4
            address = None
            for _ in range(answers):
                offset = skip_name(offset)
                record_type, record_class, _, length = struct.unpack("!HHIH", response[offset:offset+10])
                offset += 10
                if record_type == record_class == 1 and length == 4:
                    address = socket.inet_ntoa(response[offset:offset+length])
                offset += length
            assert address, "DNS forwarder returned no IPv4 address"
            rules_before = subprocess.check_output(["ip", "rule", "show"])
            subprocess.run(["ip", "route", "add", "default", "dev", "sobertest0", "table", "59877"], check=True)
            try:
                subprocess.run(["ip", "rule", "add", "from", "10.200.20.1", "lookup", "59877", "priority", "5987"], check=True)
                code = subprocess.check_output(["curl", "-fsS", "--max-time", "30", "--interface", "10.200.20.1",
                                                "--resolve", "example.com:443:" + address, "https://example.com",
                                                "-o", "/dev/null", "-w", "%{http_code}"], text=True)
                assert code == "200", "kernel TUN HTTPS failed"
            finally:
                subprocess.run(["ip", "rule", "del", "from", "10.200.20.1", "lookup", "59877", "priority", "5987"], check=False)
                subprocess.run(["ip", "route", "del", "default", "dev", "sobertest0", "table", "59877"], check=False)
            assert subprocess.check_output(["ip", "rule", "show"]) == rules_before, "test route was not cleaned up"
            print("KERNEL_TUN_OK: real interface, remote DNS forwarder, source-routed HTTPS 200, routing rules restored")
        xray = os.environ.get("SOBER_TEST_XRAY")
        if xray:
            # This is a test core inside the disposable container, never an
            # installation/replacement of the user's x-ui core on the VPS.
            xui_bin = Path("/usr/local/x-ui/bin")
            xui_bin.mkdir(parents=True, exist_ok=True)
            (xui_bin / "xray-linux-amd64").symlink_to(xray)
            checked = api({"action": "xray-check", "name": "test-hub"})
            assert checked["installed"] and all(c["ok"] for c in checked["checks"]), checked
            for shape in ("legacy_outbound", "modern_outbound"):
                outbound = integrations[0][shape]
                rule = {**integrations[0]["routing_rule"], "inboundTag": ["xui-test"]}
                xray_config = {"log": {"loglevel": "warning"},
                               "inbounds": [{"tag": "xui-test", "listen": "127.0.0.1", "port": 15080,
                                             "protocol": "http", "settings": {}}],
                               "outbounds": [outbound], "routing": {"domainStrategy": "AsIs", "rules": [rule]}}
                path = Path("/tmp/xray-" + shape + ".json")
                path.write_text(json.dumps(xray_config))
                subprocess.run([xray, "run", "-test", "-config=" + str(path)], check=True, capture_output=True)
                with Path("/tmp/xray-test.log").open("wb") as log:
                    core = subprocess.Popen([xray, "run", "-config=" + str(path)], stdout=log, stderr=log)
                try:
                    time.sleep(0.7)
                    code = subprocess.check_output(["curl", "-fsS", "--max-time", "30", "--proxy",
                                                    "http://127.0.0.1:15080", "https://example.com",
                                                    "-o", "/dev/null", "-w", "%{http_code}"], text=True)
                    assert code == "200", shape
                finally:
                    core.terminate()
                    core.wait(timeout=10)
                print("XRAY_CHAIN_OK:", shape, "Xray inbound -> local SOCKS -> camouflage -> HTTPS 200")
        if os.environ.get("SOBER_BROWSER_CHECK") == "1":
            try:
                subprocess.run(["node", str(Path(__file__).with_name("check-native-browser.mjs"))], check=True, timeout=240)
            finally:
                subprocess.run(["systemctl", "stop", "sober-tunnel-browser-wss.service"], check=False)
        print("NATIVE_PANEL_E2E_OK: pairing, save, preflight, real engines, async probe/speed, x-ui export, SOCKS HTTPS 200")
    finally:
        panel.terminate()
        panel.wait(timeout=10)


if __name__ == "__main__":
    if len(sys.argv) > 1 and sys.argv[1] == "--systemctl":
        systemctl()
    else:
        main()
