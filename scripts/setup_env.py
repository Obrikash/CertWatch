#!/usr/bin/env python3
"""Initialize local credentials without replacing an existing environment file."""
import os
from pathlib import Path
import secrets

root = Path(__file__).resolve().parents[1]
target = root / ".env"
try:
    descriptor = os.open(target, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
except FileExistsError:
    print("Using existing .env")
else:
    content = (root / ".env.example").read_text()
    content = content.replace("POSTGRES_PASSWORD=\n", "POSTGRES_PASSWORD=" + secrets.token_urlsafe(24) + "\n")
    content = content.replace("ADMIN_PASSWORD=\n", "ADMIN_PASSWORD=" + secrets.token_urlsafe(24) + "\n")
    with os.fdopen(descriptor, "w") as stream:
        stream.write(content)
    print("Created .env with random local passwords. Read ADMIN_PASSWORD there to sign in.")
