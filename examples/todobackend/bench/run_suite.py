#!/usr/bin/env python3
"""Run the official Todo-Backend browser spec (mocha) headlessly against a running server.
usage: run_suite.py <spec_dir> <api_root>   e.g. run_suite.py ./todo-backend-js-spec http://localhost:8080/todos
"""
import sys, subprocess, time, json
from playwright.sync_api import sync_playwright
spec, api = sys.argv[1], sys.argv[2]
srv = subprocess.Popen([sys.executable, "-m", "http.server", "9000", "--bind", "127.0.0.1"], cwd=spec,
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
time.sleep(1)
try:
    with sync_playwright() as p:
        b = p.chromium.launch()
        pg = b.new_page()
        pg.goto("http://localhost:9000/index.html?" + api)
        pg.wait_for_function("document.querySelector('#mocha-stats .duration em') && "
                             "(document.querySelectorAll('#mocha-report .test').length >= 15) && "
                             "document.querySelectorAll('#mocha-report .test.pending, #mocha-report .test.pass, #mocha-report .test.fail').length >= 15",
                             timeout=120000)
        time.sleep(1)
        passes = int(pg.inner_text("#mocha-stats .passes em"))
        fails = int(pg.inner_text("#mocha-stats .failures em"))
        print(f"passes={passes} failures={fails}")
        for el in pg.query_selector_all("#mocha-report .test"):
            cls = el.get_attribute("class")
            print(("PASS " if "pass" in cls else "FAIL ") + el.query_selector("h2").inner_text().split("\n")[0])
            if "fail" in cls:
                e = el.query_selector(".error")
                print("   ", e.inner_text()[:400] if e else "")
        b.close()
        sys.exit(1 if fails else 0)
finally:
    srv.terminate()
