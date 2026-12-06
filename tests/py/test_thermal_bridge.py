import json
import sys
import tempfile
import threading
import unittest
import urllib.error
import urllib.request
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(REPO_ROOT / "scripts"))

import serve_pos  # noqa: E402


class ThermalBridgeTests(unittest.TestCase):
    def test_escpos_receipt_formatting_and_32_col_width(self):
        payload = {
            "store": {
                "name": "TOKO SERAMBI BERKAH",
                "address": "Jl. Melati No. 12, Kec. Contoh, Kab. Maju",
                "phone": "081200001111",
            },
            "order": {
                "order_number": "SRB-DEMO-0999",
                "ordered_at": "2026-12-06T09:45:00+07:00",
                "customer_name": "Dapur Melati",
                "status": "UNPAID",
                "payment_method": "CASH",
                "grand_total": 153600,
                "paid_total": 50000,
                "items": [
                    {
                        "name": "Tepung Terigu Segitiga 1kg (Super Panjang Sekali)",
                        "qty": 12,
                        "unit": "KG",
                        "unit_price": 12800,
                        "line_total": 153600,
                    }
                ],
            },
        }
        raw = serve_pos.build_escpos_receipt(payload, width=32)
        self.assertTrue(raw.startswith(serve_pos.ESC_INIT))
        self.assertIn(b"TOKO SERAMBI BERKAH", raw)
        self.assertIn(b"SRB-DEMO-0999", raw)
        self.assertIn(b"Rp 153.600", raw)
        self.assertIn(b"Sisa Tagihan", raw)
        self.assertIn(b"Rp 103.600", raw)

        # Strip ESC/POS command sequences and check every printable line <= 32 chars
        stripped = (
            raw.replace(serve_pos.ESC_INIT, b"")
            .replace(serve_pos.ALIGN_LEFT, b"")
            .replace(serve_pos.ALIGN_CENTER, b"")
            .replace(serve_pos.BOLD_ON, b"")
            .replace(serve_pos.BOLD_OFF, b"")
        )
        for line in stripped.decode("ascii").splitlines():
            self.assertLessEqual(len(line), 32, f"Line exceeded 32 chars: {line!r}")

    def test_escpos_cash_overpayment_prints_tunai_and_kembalian(self):
        payload = {
            "store": {"name": "TOKO SERAMBI BERKAH"},
            "order": {
                "order_number": "SRB-DEMO-1001",
                "customer_name": "Pembeli Umum",
                "status": "PAID",
                "payment_method": "CASH",
                "grand_total": 153600,
                "paid_total": 153600,
                "cash_received": 200000,
                "change_amount": 46400,
                "items": [
                    {"name": "Tepung Segitiga", "qty": 12, "unit": "KG", "unit_price": 12800, "line_total": 153600}
                ],
            },
        }
        raw = serve_pos.build_escpos_receipt(payload, width=32)
        self.assertIn(b"Tunai", raw)
        self.assertIn(b"Rp 200.000", raw)
        self.assertIn(b"Kembalian", raw)
        self.assertIn(b"Rp 46.400", raw)

    def test_escpos_test_slip_and_unicode_sanitization(self):
        raw = serve_pos.build_escpos_receipt({"test": True, "store_name": "TOKO · UJI — 80MM"}, width=48)
        self.assertTrue(raw.startswith(serve_pos.ESC_INIT))
        self.assertIn(b"TES PRINTER THERMAL 80MM (48 KOLOM)", raw)
        self.assertIn(b"TOKO - UJI - 80MM", raw)
        self.assertIn(b"-" * 48, raw)

        raw_58 = serve_pos.build_escpos_receipt({"test": True, "store_name": "TOKO UJI"}, width=32)
        self.assertIn(b"TES PRINTER THERMAL 58MM (32 KOLOM)", raw_58)
        self.assertIn(b"-" * 32, raw_58)

    def test_escpos_80mm_receipt_fills_48_columns(self):
        payload = {
            "store": {"name": "TOKO SERAMBI BERKAH"},
            "order": {
                "order_number": "SRB-DEMO-0135",
                "customer_name": "Pembeli Umum",
                "status": "PAID",
                "payment_method": "CASH",
                "grand_total": 16500,
                "paid_total": 16500,
                "cash_received": 100000,
                "change_amount": 83500,
                "items": [
                    {"name": "Cup Puding 120ml Kotak", "qty": 1, "unit": "SLOP", "unit_price": 16500, "line_total": 16500}
                ],
            },
        }
        raw = serve_pos.build_escpos_receipt(payload, width=48)
        stripped = (
            raw.replace(serve_pos.ESC_INIT, b"")
            .replace(serve_pos.ALIGN_LEFT, b"")
            .replace(serve_pos.ALIGN_CENTER, b"")
            .replace(serve_pos.BOLD_ON, b"")
            .replace(serve_pos.BOLD_OFF, b"")
        ).decode("ascii")
        lines = stripped.splitlines()
        self.assertIn("-" * 48, lines)
        total_line = next(l for l in lines if l.startswith("TOTAL"))
        self.assertEqual(len(total_line), 48)
        self.assertTrue(total_line.endswith("Rp 16.500"))
        change_line = next(l for l in lines if l.startswith("Kembalian"))
        self.assertEqual(len(change_line), 48)
        self.assertTrue(change_line.endswith("Rp 83.500"))

    def test_inspect_rejects_regular_file_missing_and_disabled(self):
        disabled = serve_pos.inspect_printer_device("/dev/rfcomm0", enabled=False)
        self.assertEqual(disabled["code"], "DISABLED")
        self.assertFalse(disabled["ready"])

        missing = serve_pos.inspect_printer_device("/tmp/nonexistent-serambi-rfcomm99", enabled=True)
        self.assertEqual(missing["code"], "NOT_BOUND")
        self.assertFalse(missing["ready"])

        with tempfile.NamedTemporaryFile() as tmp:
            regular = serve_pos.inspect_printer_device(tmp.name, enabled=True)
            self.assertEqual(regular["code"], "NOT_CHAR_DEVICE")
            self.assertFalse(regular["ready"])
            ok, http_code, _, _ = serve_pos.write_to_thermal_device(tmp.name, b"abc", enabled=True)
            self.assertFalse(ok)
            self.assertEqual(http_code, 503)

            ok_test, code_test, _, _ = serve_pos.write_to_thermal_device(
                tmp.name, b"\x1b@TEST\n", enabled=True, allow_regular_for_test=True
            )
            self.assertTrue(ok_test)
            self.assertEqual(code_test, 200)
            tmp.seek(0)
            self.assertEqual(tmp.read(), b"\x1b@TEST\n")

    def test_http_endpoints_status_and_validation(self):
        with tempfile.NamedTemporaryFile() as fake_dev:
            server = serve_pos.create_server(
                host="127.0.0.1",
                port=0,
                web_dir=str(REPO_ROOT / "web"),
                printer_device=fake_dev.name,
                thermal_enabled=True,
            )
            port = server.server_address[1]
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            try:
                with urllib.request.urlopen(f"http://127.0.0.1:{port}/api/print/status") as res:
                    self.assertEqual(res.status, 200)
                    body = json.loads(res.read().decode("utf-8"))
                    self.assertEqual(body["code"], "NOT_CHAR_DEVICE")
                    self.assertFalse(body["ready"])

                req = urllib.request.Request(
                    f"http://127.0.0.1:{port}/api/print/thermal",
                    data=json.dumps({"test": True}).encode("utf-8"),
                    headers={"Content-Type": "application/json"},
                    method="POST",
                )
                with self.assertRaises(urllib.error.HTTPError) as ctx:
                    urllib.request.urlopen(req)
                self.assertEqual(ctx.exception.code, 503)
                err_body = json.loads(ctx.exception.read().decode("utf-8"))
                self.assertFalse(err_body["ok"])
            finally:
                server.shutdown()
                server.server_close()


if __name__ == "__main__":
    unittest.main()
