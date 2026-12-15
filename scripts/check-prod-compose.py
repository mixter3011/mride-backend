"""Verify production Compose database settings using synthetic inputs."""

import json
import os
from pathlib import Path
import subprocess
import tempfile

source = Path(__file__).resolve().parents[1] / "docker-compose.prod.yml"
proxy_source = source.with_name("docker-compose.traefik.yml")
settings = {
    "DB_USER": "fixture_user",
    "DB_PASSWORD": "fixture_$literal",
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
default = "postgresql://fixture_user:fixture_$literal@postgres:5432/fixture_db?sslmode=disable"
override = "postgresql://alternate:p%40ss@database.example.test/fixture?sslmode=require"

with tempfile.TemporaryDirectory() as directory:
    root = Path(directory)
    compose = root / "compose.yml"
    proxy = root / "proxy.yml"
    fixture = root / "fixture.env"
    compose.write_text(source.read_text().replace("env_file: .env", "env_file: fixture.env"))
    proxy.write_text(proxy_source.read_text())

    def render(file):
        return subprocess.run(
            ["docker", "compose", "--env-file", str(fixture), "-f", str(file), "config", "--format", "json"],
            env={"PATH": os.environ["PATH"]},
            text=True,
            capture_output=True,
        )

    for provided, expected in (("", default), (override, override)):
        fixture.write_text(
            "".join(f"{key}='{value}'\n" for key, value in (settings | {"DB_URL": provided}).items())
        )
        rendered = render(compose)
        assert rendered.returncode == 0 and not rendered.stderr, rendered.stderr
        services = json.loads(rendered.stdout)["services"]
        app = services["app"]["environment"]
        # Compose can escape literal dollars when it serializes the rendered model.
        assert app["DB_URL"].replace("$$", "$") == expected
        assert app["ALLOWED_EMAIL_DOMAINS"] == "example.test"
        assert app["ENV"] == "production"
        assert not app["FIREBASE_CREDENTIALS"]
        assert app["FIREBASE_CREDENTIALS_FILE"] == "/run/secrets/firebase.json"
        assert services["postgres"]["ports"][0]["host_ip"] == "127.0.0.1"
        assert services["postgres"]["environment"]["POSTGRES_PASSWORD"].replace("$$", "$") == settings["DB_PASSWORD"]
        mount = next(volume for volume in services["app"]["volumes"] if volume["target"] == app["FIREBASE_CREDENTIALS_FILE"])
        assert mount["read_only"] and not mount["bind"]["create_host_path"]

    rendered = render(proxy)
    assert rendered.returncode == 0 and not rendered.stderr, rendered.stderr
    service = json.loads(rendered.stdout)["services"]["traefik"]
    assert "--api.insecure=true" not in service["command"]
    assert all(str(port["published"]) != "8080" for port in service["ports"])

    fixture.write_text("".join(f"{key}='{value}'\n" for key, value in settings.items() if key != "JWT_SECRET"))
    rendered = render(compose)
    assert rendered.returncode != 0 and "Set JWT_SECRET for production" in rendered.stderr
