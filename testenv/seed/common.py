import json
import os
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
OUT = ROOT / "out"
OUT.mkdir(exist_ok=True)


def env() -> dict:
    vals = {}
    for line in (ROOT / ".env").read_text().splitlines():
        if line and not line.startswith("#") and "=" in line:
            k, v = line.split("=", 1)
            vals[k] = v
    vals.update({k: v for k, v in os.environ.items() if k in vals})
    return vals


def company() -> dict:
    return json.loads((OUT / "company.json").read_text())


def url(port: int) -> str:
    return f"https://{env()['PUBLIC_HOST']}:{port}"


def save(name: str, data) -> None:
    (OUT / name).write_text(json.dumps(data, ensure_ascii=False, indent=1))


def load(name: str):
    return json.loads((OUT / name).read_text())
