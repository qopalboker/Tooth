"""Run the Phase 0 binary against disposable services in a loopback-only namespace."""
import argparse
import contextlib
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time
from urllib.request import build_opener, ProxyHandler


def await_ready(process, port, url=None, command=None, env=None):
    opener = build_opener(ProxyHandler({}))
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        if process.poll() is not None:
            raise RuntimeError(f"Service on {port} exited with {process.returncode}")
        try:
            if command:
                if subprocess.run(command, env=env, stdout=subprocess.DEVNULL,
                                  stderr=subprocess.DEVNULL).returncode == 0:
                    return
            elif url:
                with opener.open(url, timeout=1) as response:
                    if response.status == 200:
                        return
            else:
                with socket.create_connection(("127.0.0.1", port), timeout=1):
                    return
        except OSError:
            pass
        time.sleep(0.1)
    raise RuntimeError(f"Service on {port} did not become ready")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("postgres-bin", "postgres-share", "redis", "test-binary"):
        parser.add_argument(f"--{name}", type=Path, required=True)
    parser.add_argument("--minio", type=Path, help="Omit to run PostgreSQL and Redis checks only")
    args = parser.parse_args()
    if os.getuid() == 0 or {name for _, name in socket.if_nameindex()} != {"lo"}:
        parser.error("Use an unprivileged user in a namespace with only loopback")
    env = {"PATH": "/usr/bin:/bin", "LANG": "C.UTF-8"}
    if libraries := os.environ.get("LD_LIBRARY_PATH"):
        env["LD_LIBRARY_PATH"] = libraries

    with tempfile.TemporaryDirectory(prefix="bita-set005-") as directory:
        root = Path(directory)
        pg, cache, storage = (root / label for label in ("pg", "redis", "minio"))
        cache.mkdir()
        storage.mkdir()
        with contextlib.ExitStack() as cleanup:
            def service(arguments, name, overrides=None):
                out = cleanup.enter_context((root / f"{name}.log").open("w+"))
                process = subprocess.Popen(
                    arguments, cwd=root, env={**env, **(overrides or {})},
                    stdout=out, stderr=subprocess.STDOUT,
                )

                def stop():
                    if process.poll() is None:
                        process.terminate()
                        try:
                            process.wait(timeout=10)
                        except subprocess.TimeoutExpired:
                            process.kill()
                            process.wait()
                cleanup.callback(stop)
                return process, out

            logs = []
            try:
                subprocess.run([
                    args.postgres_bin / "initdb", "-D", pg, "-L", args.postgres_share,
                    "--auth=trust", "--username=bita_fixture", "--locale=C", "--encoding=UTF8",
                ], cwd=root, env=env, check=True, stdout=subprocess.DEVNULL)
                sql, log = service([
                    args.postgres_bin / "postgres", "-D", pg, "-h", "127.0.0.1",
                    "-p", "15432", "-k", root,
                ], "postgres")
                logs.append(log)
                redis, log = service([
                    args.redis, "--bind", "127.0.0.1", "--port", "16379",
                    "--save", "", "--appendonly", "no", "--dir", cache,
                ], "redis")
                logs.append(log)
                if args.minio:
                    minio, log = service([
                        args.minio, "server", "--address", "127.0.0.1:19000",
                        "--console-address", "127.0.0.1:19001",
                        "--config-dir", root / "minio-config", "--certs-dir", root / "minio-certs", storage,
                    ], "minio", {
                        "MINIO_ROOT_USER": "bita-fixture-access",
                        "MINIO_ROOT_PASSWORD": "bita-fixture-password",
                        "MINIO_BROWSER": "off", "MINIO_UPDATE": "off",
                    })
                    logs.append(log)
                await_ready(sql, 15432, command=[
                    "/usr/bin/pg_isready", "-h", "127.0.0.1", "-p", "15432",
                    "-U", "bita_fixture", "-d", "postgres", "-t", "1",
                ], env=env)
                await_ready(redis, 16379)
                tests = [args.test_binary, "-test.v", "-test.timeout=90s"]
                if args.minio:
                    await_ready(minio, 19000, "http://127.0.0.1:19000/minio/health/ready")
                else:
                    print("Partial run: skipping the MinIO integration check.", flush=True)
                    tests.append("-test.skip=TestGoHTTPUploadPrivateMinIOAndLimit")
                subprocess.run(tests, cwd=root, env=env, check=True)
            except (OSError, RuntimeError, subprocess.CalledProcessError):
                for output in logs:
                    output.seek(0)
                    print(output.read())
                raise
            print("Stopped local service fixtures and released temporary data.")


if __name__ == "__main__":
    main()
