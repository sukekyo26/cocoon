#!/usr/bin/env python3
"""Take the pictures of `cocoon init` that the docs site shows: shoot.py <cocoon binary> <site directory>.

Runs the real command in a terminal with an empty home, and draws what it printed with xterm.js in Chrome.
Needs Chrome (CHROME names another program) and the network, for xterm.js and the font.
"""

import base64
import fcntl
import json
import os
import pty
import select
import shutil
import signal
import struct
import subprocess
import sys
import tempfile
import termios
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
COLS = 72
WIDTH, HEIGHT = 580, 411
SPACE, DOWN, ENTER = b" ", b"\x1b[B", b"\r"
# Picture name, rows of the terminal, title of the question per language, keys pressed at it.
PICTURES = [
    ("init-image", 21, {"en": "Base image", "ja": "ベースイメージ"}, []),
    ("init-packages", 21, {"en": "packages to install", "ja": "パッケージのカテゴリを選択"}, []),
    (
        "init-plugins",
        14,
        {"en": "Select plugins to enable", "ja": "有効化するプラグインを選択"},
        [DOWN, DOWN, SPACE, DOWN, DOWN, DOWN, DOWN, DOWN, SPACE],
    ),
]
# What cocoon asks the terminal for, and the answers: the background, the text color, what the terminal is.
ANSWERS = {
    b"\x1b]11;?": b"\x1b]11;rgb:2a2a/0e0e/1e1e\x1b\\",
    b"\x1b]10;?": b"\x1b]10;rgb:f8f8/eeee/f3f3\x1b\\",
    b"\x1b[c": b"\x1b[?62;22c",
}


def read_screen(fd):
    """Reads until nothing has come for a while."""
    output, last = b"", time.monotonic()
    while time.monotonic() - last < 0.4:
        if not select.select([fd], [], [], 0.05)[0]:
            continue
        try:
            data = os.read(fd, 65536)
        except OSError:
            break
        output, last = output + data, time.monotonic()
        for question, answer in ANSWERS.items():
            if question in data:
                os.write(fd, answer)
    return output


def record(cocoon, lang, rows, title, keys):
    """Returns what cocoon init printed up to the question with this title, with the keys pressed at it."""
    with tempfile.TemporaryDirectory() as home:
        project = Path(home, "myapp")
        project.mkdir()
        env = {
            "HOME": home, "PATH": os.environ["PATH"], "LANG": "C.UTF-8", "TERM": "xterm-256color",
            "COLORTERM": "truecolor", "COCOON_LANG": lang, "COCOON_NO_UPDATE_CHECK": "1",
        }  # fmt: skip
        pid, fd = pty.fork()
        if pid == 0:
            fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", rows, COLS, 0, 0))
            os.chdir(project)
            os.execve(cocoon, [cocoon, "init"], env)
        try:
            output = read_screen(fd)
            # The service name and the user name have no default
            for answer in (b"myapp", b"dev"):
                os.write(fd, answer + ENTER)
                screen = read_screen(fd)
                output += screen
            for _ in range(20):
                if title.encode() in screen:
                    break
                os.write(fd, ENTER)
                screen = read_screen(fd)
                output += screen
            else:
                sys.exit(f"shoot.py: cocoon init never asked {title!r}; set the title in PICTURES to the one it asks now")
            for key in keys:
                os.write(fd, key)
                output += read_screen(fd)
        finally:
            os.kill(pid, signal.SIGKILL)
            os.waitpid(pid, 0)
            os.close(fd)
    return output


class Chrome:
    """A Chrome driven over the pipe of its DevTools protocol: --screenshot does not wait for the fonts."""

    def __init__(self, program, profile):
        command_read, self.commands = os.pipe()
        self.replies, reply_write = os.pipe()
        # Chrome reads the commands at 3 and writes the replies at 4
        shell = f'exec "$@" 3<&{command_read} 4>&{reply_write}'
        options = ["--headless", "--remote-debugging-pipe", "--no-first-run", f"--user-data-dir={profile}"]
        # The setting floe takes for a container, where Chrome's own sandbox cannot start
        if os.environ.get("FLOE_CHROME_SANDBOX") == "off":
            options.append("--no-sandbox")
        self.process = subprocess.Popen(
            ["bash", "-c", shell, "bash", program, *options], pass_fds=(command_read, reply_write), stderr=subprocess.DEVNULL
        )
        os.close(command_read)
        os.close(reply_write)
        self.buffer, self.last_id, self.session = b"", 0, None

    def read(self):
        while b"\0" not in self.buffer:
            if not select.select([self.replies], [], [], 60)[0]:
                sys.exit("shoot.py: Chrome did not answer for 60 seconds; check the network, which the page loads from")
            data = os.read(self.replies, 1 << 20)
            if not data:
                sys.exit("shoot.py: Chrome ended; in a container, set FLOE_CHROME_SANDBOX=off to run it without its sandbox")
            self.buffer += data
        message, self.buffer = self.buffer.split(b"\0", 1)
        return json.loads(message)

    def send(self, method, **params):
        self.last_id += 1
        message = {"id": self.last_id, "method": method, "params": params}
        if self.session:
            message["sessionId"] = self.session
        os.write(self.commands, json.dumps(message).encode() + b"\0")
        while (reply := self.read()).get("id") != self.last_id:
            pass
        result = reply.get("result", {})
        if "error" in reply or "exceptionDetails" in result:
            sys.exit(f"shoot.py: {method} failed in Chrome: {json.dumps(reply)}")
        return result

    def close(self):
        self.process.terminate()
        self.process.wait()
        os.close(self.commands)
        os.close(self.replies)


def draw(program, output, rows, picture):
    with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as directory:
        shutil.copy(HERE / "terminal.html", directory)
        recording = {"cols": COLS, "rows": rows, "output": base64.b64encode(output).decode()}
        Path(directory, "recording.js").write_text(f"const recording = {json.dumps(recording)};\n")
        chrome = Chrome(program, f"{directory}/profile")
        try:
            target = chrome.send("Target.createTarget", url="about:blank")["targetId"]
            chrome.session = chrome.send("Target.attachToTarget", targetId=target, flatten=True)["sessionId"]
            chrome.send("Emulation.setDeviceMetricsOverride", width=WIDTH, height=HEIGHT, deviceScaleFactor=2, mobile=False)
            chrome.send("Page.enable")
            chrome.send("Page.navigate", url=f"file://{directory}/terminal.html")
            while chrome.read().get("method") != "Page.loadEventFired":
                pass
            chrome.send("Runtime.evaluate", expression="drawn", awaitPromise=True)
            picture.write_bytes(base64.b64decode(chrome.send("Page.captureScreenshot", format="png")["data"]))
        finally:
            chrome.close()


def main():
    if len(sys.argv) != 3:
        sys.exit("usage: shoot.py <cocoon binary> <site directory>")
    cocoon, site = os.path.abspath(sys.argv[1]), Path(sys.argv[2]).resolve()
    chrome = shutil.which(os.environ.get("CHROME", "google-chrome"))
    if not chrome:
        sys.exit("shoot.py: Chrome not found; install it, or name the program in CHROME")
    for lang in ("ja", "en"):
        (site / lang / "images").mkdir(exist_ok=True)
        for name, rows, titles, keys in PICTURES:
            picture = site / lang / "images" / f"{name}.png"
            draw(chrome, record(cocoon, lang, rows, titles[lang], keys), rows, picture)
            print(picture)


if __name__ == "__main__":
    main()
