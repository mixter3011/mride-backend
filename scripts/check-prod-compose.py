"""Verify production Compose database settings using synthetic inputs."""

import json
import os
from pathlib import Path
import subprocess
import tempfile

source = Path(__file__).resolve().parents[1] / "docker-compose.prod.yml"
settings = {
    "DB_USER": "fixture_user",
    "DB_PASSWORD": "fixture_password",
    "DB_NAME": "fixture_db",
    "JWT_SECRET": "fixture-signing-key",
    "ALLOWED_EMAIL_DOMAINS": "example.test",
    "FIREBASE_CREDENTIALS": "",
    "FIREBASE_PROJECT_ID": "",
    "RESEND_API_KEY": "",
    "TWILIO_SID": "",
    "TWILIO_TOKEN": "",
    "TWILIO_PHONE": "",
}
default = "postgresql://fixture_user:fixture_password@postgres:5432/fixture_db?sslmode=disable"
override = "postgresql://alternate:p%40ss@database.example.test/fixture?sslmode=require"

with tempfile.TemporaryDirectory() as directory:
    root = Path(directory)
    compose = root / "compose.yml"
    fixture = root / "fixture.env"
    compose.write_text(source.read_text().replace("env_file: .env", "env_file: fixture.env"))
    for provided, expected in (("", default), (override, override)):
        fixture.write_text("".join(f"{key}={value}\n" for key, value in (settings | {"DB_URL": provided}).items()))
        rendered = subprocess.check_output(
            ["docker", "compose", "--env-file", str(fixture), "-f", str(compose), "config", "--format", "json"],
            env={"PATH": os.environ["PATH"]},
            text=True,
        )
        app = json.loads(rendered)["services"]["app"]["environment"]
        assert app["DB_URL"] == expected
        assert app["ALLOWED_EMAIL_DOMAINS"] == "example.test"
