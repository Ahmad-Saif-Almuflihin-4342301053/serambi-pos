#!/usr/bin/env python3
"""
Serambi POS — Local Web Server + Bluetooth Thermal ESC/POS Bridge (58mm).

Standard Library only (zero third-party dependencies).
Serves `web/` static files and exposes:
  - GET  /api/print/status   : Inspect /dev/rfcomm0 readiness & permissions
  - POST /api/print/thermal  : Format 32-column ESC/POS receipt & write to serial device

Feature flag:
  SERAMBI_THERMAL_PRINT=1 (default) | 0 (disable direct thermal endpoint)
  SERAMBI_PRINTER_DEVICE=/dev/rfcomm0 (default)
"""

from __future__ import annotations

import argparse
import datetime
import functools
import http.server
import json
import os
import re
import stat
import textwrap
import threading
from pathlib import Path
from typing import Any

ESC_INIT = b"\x1b@"
ALIGN_LEFT = b"\x1ba\x00"
ALIGN_CENTER = b"\x1ba\x01"
BOLD_ON = b"\x1bE\x01"
BOLD_OFF = b"\x1bE\x00"

MAX_PAYLOAD_BYTES = 16 * 1024
DEFAULT_WIDTH = 48
ALLOWED_WIDTHS = (32, 42, 48)
PRINT_LOCK = threading.Lock()

UNICODE_ASCII_MAP = str.maketrans(
    {
        "·": "-",
        "•": "-",
        "×": "x",
        "–": "-",
        "—": "-",
        "−": "-",
        "≥": ">=",
        "≤": "<=",
        "“": '"',
        "”": '"',
        "‘": "'",
        "’": "'",
    }
)


def is_thermal_enabled(env: dict[str, str] | None = None) -> bool:
    source = os.environ if env is None else env
    raw = str(source.get("SERAMBI_THERMAL_PRINT", "1")).strip().lower()
    return raw not in {"0", "false", "no", "off"}


def sanitize_ascii(text: Any) -> str:
    clean = str(text or "").translate(UNICODE_ASCII_MAP)
    clean = re.sub(r"[\x00-\x08\x0b-\x1f\x7f]", "", clean)
    return clean.encode("ascii", errors="replace").decode("ascii")


def format_rp(amount: Any) -> str:
    try:
        n = int(round(float(amount or 0)))
    except (TypeError, ValueError):
        n = 0
    sign = "-" if n < 0 else ""
    digits = f"{abs(n):,}".replace(",", ".")
    return f"{sign}Rp {digits}"


def pad_lr(left: str, right: str, width: int = DEFAULT_WIDTH) -> str:
    left_s = sanitize_ascii(left).strip()
    right_s = sanitize_ascii(right).strip()
    if len(right_s) >= width:
        return right_s[:width]
    max_left = max(1, width - len(right_s) - 1)
    if len(left_s) > max_left:
        left_s = left_s[: max_left - 1] + "." if max_left > 2 else left_s[:max_left]
    spaces = max(1, width - len(left_s) - len(right_s))
    return f"{left_s}{' ' * spaces}{right_s}"


def wrap_lines(text: str, width: int = DEFAULT_WIDTH) -> list[str]:
    clean = sanitize_ascii(text).strip()
    if not clean:
        return []
    return textwrap.wrap(clean, width=width, break_long_words=True) or [clean[:width]]


def format_timestamp(iso_str: Any) -> str:
    raw = str(iso_str or "").strip()
    if raw:
        try:
            dt = datetime.datetime.fromisoformat(raw.replace("Z", "+00:00"))
            dt_local = dt.astimezone()
            return dt_local.strftime("%d/%m/%Y %H:%M")
        except ValueError:
            pass
    return datetime.datetime.now().strftime("%d/%m/%Y %H:%M")


def status_label_id(status: Any) -> str:
    mapping = {
        "PAID": "LUNAS",
        "UNPAID": "BELUM LUNAS (PIUTANG)",
        "WAITING_APPROVAL": "MENUNGGU CEK MUTASI",
        "PENDING": "ANTREAN",
        "VOIDED": "DIBATALKAN",
    }
    return mapping.get(str(status or "").upper(), sanitize_ascii(status).upper() or "-")


def build_escpos_receipt(payload: dict[str, Any], width: int = DEFAULT_WIDTH) -> bytes:
    """Build 58mm (32-column) ESC/POS raw bytes from structured JSON payload."""
    sep = ("-" * width + "\n").encode("ascii")
    out = bytearray()
    out += ESC_INIT

    if payload.get("test") is True:
        store_name = sanitize_ascii(payload.get("store_name") or "SERAMBI POS")
        device = sanitize_ascii(payload.get("device") or "/dev/rfcomm0")
        paper_label = "80MM (48 KOLOM)" if width >= 48 else "58MM (32 KOLOM)"
        out += ALIGN_CENTER + BOLD_ON
        out += f"{store_name[:width]}\n".encode("ascii")
        out += f"TES PRINTER THERMAL {paper_label}\n".encode("ascii")
        out += BOLD_OFF + ALIGN_LEFT + sep
        out += f"Waktu : {format_timestamp(None)}\n".encode("ascii")
        out += f"Port  : {device[: width - 8]}\n".encode("ascii")
        out += f"Lebar : {width} karakter\n".encode("ascii")
        out += b"Status: TERHUBUNG & SIAP CETAK\n"
        out += sep + ALIGN_CENTER
        out += b"Serambi POS - Open Source\n\n\n\n"
        return bytes(out)

    store = payload.get("store") or {}
    order = payload.get("order") or {}
    items = order.get("items") or []

    store_name = sanitize_ascii(store.get("name") or "SERAMBI POS")
    store_addr = sanitize_ascii(store.get("address") or "")
    store_phone = sanitize_ascii(store.get("phone") or "")

    out += ALIGN_CENTER + BOLD_ON
    for line in wrap_lines(store_name, width):
        out += f"{line}\n".encode("ascii")
    out += BOLD_OFF
    for line in wrap_lines(store_addr, width):
        out += f"{line}\n".encode("ascii")
    if store_phone:
        out += f"Telp: {store_phone[: width - 6]}\n".encode("ascii")

    out += ALIGN_LEFT + sep
    out += f"No : {sanitize_ascii(order.get('order_number') or '-')[: width - 5]}\n".encode("ascii")
    out += f"Tgl: {format_timestamp(order.get('ordered_at'))}\n".encode("ascii")
    cust_name = sanitize_ascii(order.get("customer_name") or "Pembeli Umum")
    queue_label = sanitize_ascii(order.get("queue_label") or "")
    cust_line = f"{cust_name} ({queue_label})" if queue_label and cust_name == "Pembeli Umum" else cust_name
    for line in wrap_lines(f"Plg: {cust_line}", width):
        out += f"{line}\n".encode("ascii")
    out += BOLD_ON
    out += f"Sts: {status_label_id(order.get('status'))[: width - 5]}\n".encode("ascii")
    out += BOLD_OFF + sep

    for it in items:
        name = sanitize_ascii(it.get("name") or "-")
        for line in wrap_lines(name, width):
            out += f"{line}\n".encode("ascii")
        qty = it.get("qty", 0)
        qty_str = str(int(qty)) if float(qty).is_integer() else str(qty)
        unit = sanitize_ascii(it.get("unit") or "")
        left = f" {qty_str} {unit} x {format_rp(it.get('unit_price'))}"
        right = format_rp(it.get("line_total"))
        out += f"{pad_lr(left, right, width)}\n".encode("ascii")

    out += sep + BOLD_ON
    out += f"{pad_lr('TOTAL', format_rp(order.get('grand_total')), width)}\n".encode("ascii")
    out += BOLD_OFF

    method = sanitize_ascii(order.get("payment_method") or "")
    if method:
        out += f"{pad_lr('Bayar', method, width)}\n".encode("ascii")

    if str(order.get("status") or "").upper() == "UNPAID":
        grand = float(order.get("grand_total") or 0)
        paid = float(order.get("paid_total") or 0)
        rem = max(0, round(grand - paid))
        out += f"{pad_lr('DP / Dibayar', format_rp(paid), width)}\n".encode("ascii")
        out += BOLD_ON
        out += f"{pad_lr('Sisa Tagihan', format_rp(rem), width)}\n".encode("ascii")
        out += BOLD_OFF
    else:
        cash_received = float(order.get("cash_received") or 0)
        if cash_received > 0:
            grand = float(order.get("grand_total") or 0)
            raw_change = order.get("change_amount")
            change = max(0, round(float(raw_change))) if raw_change is not None else max(0, round(cash_received - grand))
            out += f"{pad_lr('Tunai', format_rp(cash_received), width)}\n".encode("ascii")
            out += BOLD_ON
            out += f"{pad_lr('Kembalian', format_rp(change), width)}\n".encode("ascii")
            out += BOLD_OFF

    out += sep + ALIGN_CENTER
    out += b"Terima kasih sudah berbelanja\n"
    out += b"\n\n\n"
    return bytes(out)


def inspect_printer_device(device_path: str, enabled: bool = True) -> dict[str, Any]:
    if not enabled:
        return {
            "enabled": False,
            "device": device_path,
            "exists": False,
            "is_char_device": False,
            "writable": False,
            "ready": False,
            "code": "DISABLED",
            "message": "Fitur cetak thermal langsung dinonaktifkan (SERAMBI_THERMAL_PRINT=0).",
            "hint": "",
        }

    if not os.path.exists(device_path):
        return {
            "enabled": True,
            "device": device_path,
            "exists": False,
            "is_char_device": False,
            "writable": False,
            "ready": False,
            "code": "NOT_BOUND",
            "message": f"Port Bluetooth {device_path} belum terpasang.",
            "hint": f"Jalankan: sudo rfcomm bind 0 <MAC_PRINTER> 1",
        }

    try:
        st = os.stat(device_path)
    except OSError as exc:
        return {
            "enabled": True,
            "device": device_path,
            "exists": True,
            "is_char_device": False,
            "writable": False,
            "ready": False,
            "code": "STAT_ERROR",
            "message": f"Gagal memeriksa {device_path}: {exc.strerror or exc}",
            "hint": "",
        }

    is_chr = stat.S_ISCHR(st.st_mode)
    if not is_chr:
        return {
            "enabled": True,
            "device": device_path,
            "exists": True,
            "is_char_device": False,
            "writable": False,
            "ready": False,
            "code": "NOT_CHAR_DEVICE",
            "message": f"{device_path} bukan port serial Bluetooth (terdeteksi file biasa).",
            "hint": f"Jalankan: sudo rfcomm release 0 && sudo rm {device_path} && sudo rfcomm bind 0 <MAC_PRINTER> 1",
        }

    writable = os.access(device_path, os.W_OK)
    if not writable:
        return {
            "enabled": True,
            "device": device_path,
            "exists": True,
            "is_char_device": True,
            "writable": False,
            "ready": False,
            "code": "PERMISSION_DENIED",
            "message": f"Izin tulis ke {device_path} ditolak untuk user saat ini.",
            "hint": f"Jalankan: sudo chmod 666 {device_path} (sementara) atau sudo usermod -aG dialout $USER (permanen)",
        }

    return {
        "enabled": True,
        "device": device_path,
        "exists": True,
        "is_char_device": True,
        "writable": True,
        "ready": True,
        "code": "READY",
        "message": f"Printer thermal siap di {device_path}",
        "hint": "",
    }


def write_to_thermal_device(
    device_path: str,
    data: bytes,
    *,
    enabled: bool = True,
    lock: threading.Lock | None = None,
    allow_regular_for_test: bool = False,
) -> tuple[bool, int, str, str]:
    status = inspect_printer_device(device_path, enabled=enabled)
    if not status["enabled"]:
        return False, 503, status["message"], status["hint"]
    if not allow_regular_for_test and not status["ready"]:
        http_code = 403 if status["code"] == "PERMISSION_DENIED" else 503
        return False, http_code, status["message"], status["hint"]

    guard = lock if lock is not None else PRINT_LOCK
    with guard:
        try:
            with open(device_path, "wb", buffering=0) as dev:
                dev.write(data)
                dev.flush()
            return True, 200, f"Berhasil dicetak ke {device_path}.", ""
        except PermissionError:
            return (
                False,
                403,
                f"Izin tulis ke {device_path} ditolak.",
                f"Jalankan: sudo chmod 666 {device_path}",
            )
        except OSError as exc:
            return (
                False,
                503,
                f"Gagal terhubung ke printer di {device_path} ({exc.strerror or exc}). Pastikan printer menyala dan tidak tersambung ke perangkat lain.",
                "",
            )


class SerambiPosHandler(http.server.SimpleHTTPRequestHandler):
    printer_device: str = "/dev/rfcomm0"
    thermal_enabled: bool = True
    default_columns: int = DEFAULT_WIDTH

    def end_headers(self) -> None:
        if self.path.endswith((".html", ".js", ".css")) or self.path.startswith("/api/"):
            self.send_header("Cache-Control", "no-store")
        super().end_headers()

    def _send_json(self, code: int, body: dict[str, Any]) -> None:
        raw = json.dumps(body, ensure_ascii=False).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self) -> None:
        if self.path.split("?", 1)[0] == "/api/print/status":
            status = inspect_printer_device(self.printer_device, enabled=self.thermal_enabled)
            self._send_json(200, status)
            return
        super().do_GET()

    def do_POST(self) -> None:
        if self.path.split("?", 1)[0] != "/api/print/thermal":
            self._send_json(404, {"ok": False, "error": "Endpoint tidak ditemukan."})
            return

        try:
            content_len = int(self.headers.get("Content-Length", "0"))
        except ValueError:
            self._send_json(400, {"ok": False, "error": "Header Content-Length tidak valid."})
            return

        if content_len <= 0 or content_len > MAX_PAYLOAD_BYTES:
            self._send_json(400, {"ok": False, "error": "Ukuran data cetak tidak valid (maks 16 KB)."})
            return

        try:
            raw_body = self.rfile.read(content_len)
            payload = json.loads(raw_body.decode("utf-8"))
        except (UnicodeDecodeError, json.JSONDecodeError):
            self._send_json(400, {"ok": False, "error": "Format JSON tidak valid."})
            return

        if not isinstance(payload, dict):
            self._send_json(400, {"ok": False, "error": "Payload cetak harus berupa objek JSON."})
            return

        if payload.get("test") is True:
            payload["device"] = self.printer_device
        elif not isinstance(payload.get("order"), dict):
            self._send_json(400, {"ok": False, "error": "Data order wajib disertakan untuk cetak struk."})
            return

        req_cols = payload.get("columns")
        try:
            cols = int(req_cols) if req_cols is not None else self.default_columns
        except (TypeError, ValueError):
            cols = self.default_columns
        if cols not in ALLOWED_WIDTHS:
            cols = self.default_columns

        receipt_bytes = build_escpos_receipt(payload, width=cols)
        ok, http_code, msg, hint = write_to_thermal_device(
            self.printer_device,
            receipt_bytes,
            enabled=self.thermal_enabled,
        )
        self._send_json(
            http_code,
            {
                "ok": ok,
                "message": msg,
                "hint": hint,
                "bytes": len(receipt_bytes),
                "columns": cols,
                "device": self.printer_device,
            },
        )


def create_server(
    host: str,
    port: int,
    web_dir: str,
    printer_device: str,
    thermal_enabled: bool,
    default_columns: int = DEFAULT_WIDTH,
) -> http.server.ThreadingHTTPServer:
    class ConfiguredHandler(SerambiPosHandler):
        pass

    ConfiguredHandler.printer_device = printer_device
    ConfiguredHandler.thermal_enabled = thermal_enabled
    ConfiguredHandler.default_columns = default_columns if default_columns in ALLOWED_WIDTHS else DEFAULT_WIDTH
    handler_factory = functools.partial(ConfiguredHandler, directory=web_dir)
    return http.server.ThreadingHTTPServer((host, port), handler_factory)


def main() -> None:
    repo_root = Path(__file__).resolve().parent.parent
    default_web_dir = str(repo_root / "web")

    parser = argparse.ArgumentParser(description="Serambi POS Local Server + Thermal ESC/POS Bridge")
    parser.add_argument("--bind", default="127.0.0.1", help="Bind address (use 0.0.0.0 for LAN/HP)")
    parser.add_argument("--port", type=int, default=8772, help="HTTP port (default: 8772)")
    parser.add_argument("--directory", default=default_web_dir, help="Static web directory")
    parser.add_argument(
        "--printer-device",
        default=os.environ.get("SERAMBI_PRINTER_DEVICE", "/dev/rfcomm0"),
        help="Thermal serial/rfcomm device path (default: /dev/rfcomm0)",
    )
    parser.add_argument(
        "--columns",
        type=int,
        default=int(os.environ.get("SERAMBI_PRINTER_COLUMNS", str(DEFAULT_WIDTH))),
        help="Default thermal print columns: 32 (58mm) or 48 (80mm, default)",
    )
    args = parser.parse_args()

    thermal_enabled = is_thermal_enabled()
    status = inspect_printer_device(args.printer_device, enabled=thermal_enabled)
    server = create_server(
        host=args.bind,
        port=args.port,
        web_dir=args.directory,
        printer_device=args.printer_device,
        thermal_enabled=thermal_enabled,
        default_columns=args.columns,
    )
    print(f"Serambi POS berjalan di http://{args.bind}:{args.port}/prototype.html", flush=True)
    print(f"Thermal Bridge ({args.printer_device}): [{status['code']}] {status['message']}", flush=True)
    if status["hint"]:
        print(f"Petunjuk: {status['hint']}", flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        print("\nServer dihentikan.", flush=True)
    finally:
        server.server_close()


if __name__ == "__main__":
    main()
