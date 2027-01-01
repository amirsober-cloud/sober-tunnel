"""Deterministic tests; never access a real device or socket."""
import importlib.util
import stat
import unittest
from pathlib import Path
from unittest.mock import patch, Mock

spec = importlib.util.spec_from_file_location("direct_host", Path(__file__).with_name("check-direct-host.py"))
mod = importlib.util.module_from_spec(spec)
spec.loader.exec_module(mod)
BOTH = (1 << mod.CAP_NET_ADMIN) | (1 << mod.CAP_NET_RAW)


class HostPreflightTests(unittest.TestCase):
    def test_mask(self):
        self.assertEqual(mod.effective_caps(f"Name: python\nCapEff:\t{BOTH:016x}\n"), BOTH)
        self.assertIsNone(mod.effective_caps("CapEff: invalid"))
        self.assertIsNone(mod.effective_caps("CapEff: -1"))
        self.assertIsNone(mod.effective_caps("Name: python"))

    def test_tun_status(self):
        with patch.object(mod, "TUN") as tun, patch.object(mod.os, "access") as access:
            tun.stat.return_value = Mock(st_mode=stat.S_IFCHR)
            access.return_value = True
            self.assertEqual(mod.inspect_tun(), "accessible")
            access.return_value = False
            self.assertEqual(mod.inspect_tun(), "access_denied")
            tun.stat.return_value = Mock(st_mode=stat.S_IFREG)
            self.assertEqual(mod.inspect_tun(), "not_character_device")
            tun.stat.side_effect = FileNotFoundError()
            self.assertEqual(mod.inspect_tun(), "missing")
            tun.stat.side_effect = PermissionError()
            self.assertEqual(mod.inspect_tun(), "unknown")

    def test_report_cases(self):
        cases = [
            (BOTH, "accessible", "prerequisites_present"),
            (0, "accessible", "prerequisite_missing"),
            (1 << mod.CAP_NET_RAW, "accessible", "prerequisite_missing"),
            (BOTH, "missing", "prerequisite_missing"),
            (BOTH, "access_denied", "prerequisite_missing"),
            (BOTH, "not_character_device", "prerequisite_missing"),
            (None, "accessible", "inconclusive"),
            (BOTH, "unknown", "inconclusive"),
        ]
        for caps, tun, expected in cases:
            with self.subTest(caps=caps, tun=tun), patch.object(mod.platform, "system", return_value="Linux"), patch.object(mod, "inspect_caps", return_value=caps), patch.object(mod, "inspect_tun", return_value=tun):
                result = mod.report()
                self.assertEqual(result["local_status"], expected)
                self.assertFalse(result["traffic_sent"])
                self.assertEqual(result["end_to_end_path"], "not_tested")
                self.assertEqual(result["provider_authorization"], "not_checked")
                self.assertEqual(result["runtime_service_permissions"], "not_checked")

    def test_non_linux_does_not_inspect_linux_paths(self):
        with patch.object(mod.platform, "system", return_value="Windows"), patch.object(mod, "inspect_caps") as caps, patch.object(mod, "inspect_tun") as tun:
            result = mod.report()
            self.assertEqual(result["local_status"], "unsupported")
            caps.assert_not_called()
            tun.assert_not_called()


if __name__ == "__main__":
    unittest.main()
