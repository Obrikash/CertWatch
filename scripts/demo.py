#!/usr/bin/env python3
"""Seed or rotate the explicitly selected local demonstration environment."""
import http.cookiejar
import json
import os
from pathlib import Path
import sys
import urllib.request

root = Path(__file__).resolve().parents[1]
settings = {}
if (root / ".env").exists():
    for line in (root / ".env").read_text().splitlines():
        if line.strip() and not line.lstrip().startswith("#") and "=" in line:
            key, value = line.split("=", 1)
            value = value.strip()
            if len(value) > 1 and value[0] == value[-1] and value[0] in "\"'":
                value = value[1:-1]
            settings[key.strip()] = value
settings.update(os.environ)
action = sys.argv[1] if len(sys.argv) == 2 else ""

def request(client, base, path, payload=None):
    req = urllib.request.Request(base + path, data=None if payload is None else json.dumps(payload).encode(), headers={"Content-Type": "application/json"})
    with client.open(req, timeout=40) as response:
        raw = response.read()
        return json.loads(raw) if raw else None

if action == "rotate":
    base = "http://127.0.0.1:" + settings.get("DEMO_CONTROL_PORT", "9081")
    req = urllib.request.Request(base + "/rotate", method="POST")
    with urllib.request.urlopen(req, timeout=5):
        pass
    print("Demo certificate changed. Use 'Проверить сейчас' or wait for the next scheduled check.")
elif action == "seed":
    base = "http://127.0.0.1:" + settings.get("WEB_PORT", "3000")
    client = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
    request(client, base, "/api/v1/auth/login", {"username": settings.get("ADMIN_USERNAME", "admin"), "password": settings["ADMIN_PASSWORD"]})
    existing = set()
    for archived in ("false", "true"):
        offset = 0
        while True:
            page = request(client, base, f"/api/v1/services?archived={archived}&limit=100&offset={offset}")
            existing.update((item["host"], item["port"]) for item in page["items"])
            offset += len(page["items"])
            if offset >= page["total"]:
                break
    examples = [
        ("Основной сайт", "Инфраструктура"), ("API приложения", "Разработка"),
        ("Внутренний портал", "Инфраструктура"), ("Старый тестовый стенд", "Разработка"),
        ("Новый тестовый стенд", "Разработка"), ("Сервис для замены", "Инфраструктура"),
        ("Недоступный сервис", "Служба поддержки"),
    ]
    added = 0
    for i, (name, owner) in enumerate(examples):
        if ("fixture", 8443+i) in existing:
            continue
        request(client, base, "/api/v1/services", {"name": name, "host": "fixture", "port": 8443+i, "owner": owner, "notes": "Локальный демонстрационный TLS-сервис. Сертификаты создаются тестовым контейнером."})
        added += 1
    print(f"Added {added} demo services. Open {base}. Login: " + settings.get("ADMIN_USERNAME", "admin") + "; password: ADMIN_PASSWORD in .env.")
else:
    raise SystemExit("Usage: python3 scripts/demo.py seed|rotate")
