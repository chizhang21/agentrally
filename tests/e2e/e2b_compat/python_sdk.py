"""Unmodified pinned SDKs. Lifecycle may be synthetic; envd always executes work."""
import asyncio
import os
import time
from e2b import Sandbox, AsyncSandbox, SandboxQuery
from e2b import CommandExitException


def sync_suite():
    box = Sandbox.create("base", timeout=180, metadata={"purpose": "测试%+=value"})
    assert box.is_running()
    if not os.getenv("E2B_FIXTURE_LIFECYCLE"):
        proof = box.commands.run('test "$(id -u)" != 0 && test ! -e /var/run/secrets/kubernetes.io/serviceaccount/token && pwd')
        assert proof.stdout.strip() == "/tmp/e2b"

    observed = []
    started = time.monotonic()
    result = box.commands.run("printf first; sleep 0.25; printf second; printf err >&2", on_stdout=lambda s: observed.append((time.monotonic(), s)))
    assert result.stdout == "firstsecond" and result.stderr == "err"
    assert observed and observed[0][0] - started < 0.23, observed
    try:
        box.commands.run("printf failed; exit 7")
        raise AssertionError("nonzero command succeeded")
    except CommandExitException as e:
        assert e.exit_code == 7
    process = box.commands.run("cat", background=True, stdin=True)
    process.send_stdin("hello 世界\n")
    process.close_stdin()
    assert process.wait().stdout == "hello 世界\n"
    process = box.commands.run("sleep 0.3; printf reconnect", background=True)
    assert box.commands.connect(process.pid).wait().stdout == "reconnect"
    process = box.commands.run("sleep 30", background=True)
    assert any(p.pid == process.pid for p in box.commands.list())
    assert process.kill()
    box.files.write("data.bin", bytes([0, 255, 1, 128]))
    assert bytes(box.files.read("data.bin", format="bytes")) == bytes([0, 255, 1, 128])
    box.files.write("hello.txt", "你好\n")
    assert box.files.read("hello.txt") == "你好\n"
    box.files.write_files([{"path": "multi/a", "data": "a"}, {"path": "multi/b", "data": b"b"}])
    assert box.files.get_info("multi/a").name == "a"
    assert len(box.files.list("multi")) == 2
    assert box.files.make_dir("directory")
    assert not box.files.make_dir("directory")
    box.files.rename("hello.txt", "moved.txt")
    assert box.files.exists("moved.txt")
    box.files.remove("moved.txt")
    assert not box.files.exists("moved.txt")
    items = Sandbox.list(query=SandboxQuery(metadata={"purpose": "测试%+=value"}), limit=1).next_items()
    assert items == [] if os.getenv("E2B_FIXTURE_LIFECYCLE") else items[0].sandbox_id == box.sandbox_id
    info = box.get_info()
    assert info.sandbox_id == box.sandbox_id
    box.set_timeout(120)
    connected = Sandbox.connect(box.sandbox_id, timeout=120)
    assert connected.commands.run("printf connected").stdout == "connected"
    assert box.kill()


async def async_suite():
    box = await AsyncSandbox.create("base", timeout=180)
    assert await box.is_running()
    result = await box.commands.run("printf async; printf error >&2")
    assert result.stdout == "async" and result.stderr == "error"
    await box.files.write("async.txt", "异步")
    assert await box.files.read("async.txt") == "异步"
    process = await box.commands.run("cat", background=True, stdin=True)
    await process.send_stdin("async stdin")
    await process.close_stdin()
    assert (await process.wait()).stdout == "async stdin"
    assert await box.kill()


if __name__ == "__main__":
    sync_suite()
    asyncio.run(async_suite())
    print("Python sync/async SDK passed")
