#!/usr/bin/env python3
"""Probe each venue's website and rank how easy its events are to extract.

Usage: python3 -I amarach/survey.py amarach/venues-seed.tsv > amarach/venues-survey.json

For each venue: fetch the home page, find a likely events/what's-on page and
fetch that too, then look for signals, from easiest to hardest:
  A  structured: JSON-LD Event objects, iCal feeds, WordPress events REST API,
     Next.js/Nuxt page data with events in it
  B  server-rendered HTML: dated listings and ticket links in the raw HTML
  C  JS-rendered: events page exists but the raw HTML has little text/dates
     (needs the site's JSON API or a headless browser)
  D  images / free text only: needs an LLM (posters, prose schedules)
  E  unreachable / blocked / no events found
"""
import concurrent.futures as cf
import csv
import json
import re
import subprocess
import sys
import urllib.parse

UA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131 Safari/537.36"
EVENT_TYPES = r"(?:Event|MusicEvent|TheaterEvent|ComedyEvent|SportsEvent|DanceEvent|ScreeningEvent|ExhibitionEvent|Festival|EducationEvent|SocialEvent|ChildrensEvent|LiteraryEvent)"
EVENTS_LINK = re.compile(r'href="([^"#]*(?:what-?s-?on|whatson|events?|listings|gigs|shows|programme|calendar|fixtures|mass-times|line-?up|tickets)[^"#]*)"', re.I)
MONTHS = r"(?:Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Sept|Oct|Nov|Dec)[a-z]*"
DATE_RE = re.compile(
    rf"\b\d{{1,2}}(?:st|nd|rd|th)?\s+{MONTHS}\b|\b{MONTHS}\s+\d{{1,2}}(?:st|nd|rd|th)?\b|\b\d{{1,2}}[/.-]\d{{1,2}}[/.-]\d{{2,4}}\b|\b20\d\d-\d\d-\d\d\b",
    re.I,
)
TICKET_HOSTS = {
    "ticketmaster": r"ticketmaster\.(?:ie|co\.uk|com)/[^\"']*event",
    "eventbrite": r"eventbrite\.[a-z.]+/e/",
    "ticketsolve": r"ticketsolve\.com",
    "tickets.ie": r"tickets\.ie/",
    "dice": r"dice\.fm/event",
    "seetickets": r"seetickets\.com",
    "eventim": r"eventim\.(?:ie|co\.uk)",
    "universe": r"universe\.com/events",
    "fatsoma": r"fatsoma\.com",
}
PLATFORMS = {
    "wix": r"wix\.com|wixstatic",
    "squarespace": r"squarespace",
    "wordpress": r"wp-content|wp-json",
    "shopify": r"cdn\.shopify",
    "nextjs": r"__NEXT_DATA__|/_next/static",
    "nuxt": r"__NUXT__|/_nuxt/",
    "drupal": r"Drupal|/sites/default/files",
    "webflow": r"webflow",
    "cloudflare-challenge": r"<title>Just a moment\.\.\.</title>|cf-chl-bypass|Attention Required! \| Cloudflare",
}


def fetch(url, timeout=20):
    """GET via the system curl (uses the OS trust store). Returns (status, final_url, body).
    Some servers break curl's HTTP/2 (exit 92) or TLS defaults, so a failure is retried over HTTP/1.1."""
    r = _curl(url, timeout, [])
    if r[0] == 0:
        r = _curl(url, timeout, ["--http1.1"])
    return r


def _curl(url, timeout, extra):
    marker = "\n@@CURL@@"
    try:
        out = subprocess.run(
            ["curl", "-sL", *extra, "--compressed", "--max-time", str(timeout), "--max-filesize", "4000000",
             "-A", UA, "-H", "Accept: text/html,application/json,*/*",
             "-w", marker + "%{http_code} %{url_effective}", url],
            capture_output=True, timeout=timeout + 5,
        ).stdout.decode("utf-8", "ignore")
    except subprocess.TimeoutExpired:
        return 0, url, "ERR timeout"
    body, _, tail = out.rpartition(marker)
    code, _, final = tail.partition(" ")
    status = int(code) if code.isdigit() else 0
    return status, final or url, body


def visible_text(html):
    s = re.sub(r"(?is)<(script|style|noscript|svg)[^>]*>.*?</\1>", " ", html)
    s = re.sub(r"<[^>]+>", " ", s)
    return re.sub(r"\s+", " ", s)


def jsonld_events(html):
    n = 0
    for block in re.findall(r'(?is)<script[^>]+application/ld\+json[^>]*>(.*?)</script>', html):
        n += len(re.findall(rf'"@type"\s*:\s*\[?\s*"{EVENT_TYPES}"', block))
    return n


def signals(html):
    text = visible_text(html)
    sig = {
        "jsonld_events": jsonld_events(html),
        "ical": len(set(re.findall(r'href="([^"]+\.ics[^"]*|webcal:[^"]+)"', html, re.I))),
        "dates_in_text": len(DATE_RE.findall(text)),
        "text_chars": len(text),
        "tickets": {k: len(set(re.findall(p, html, re.I))) for k, p in TICKET_HOSTS.items()},
        "platform": [k for k, p in PLATFORMS.items() if re.search(p, html)],
        "embedded_data_events": 0,
        "img_posters": len(re.findall(r'alt="[^"]*(?:poster|flyer|line-?up|music|bingo|gig)[^"]*"', html, re.I)),
    }
    sig["tickets"] = {k: v for k, v in sig["tickets"].items() if v}
    for m in re.findall(r'(?is)<script[^>]*(?:id="__NEXT_DATA__"|>window\.__NUXT__)[^>]*>(.*?)</script>', html):
        sig["embedded_data_events"] += len(re.findall(r'"(?:startDate|start_date|eventDate|event_date|starts_at|dateTime|performanceDate)"', m))
    return sig


def merge(a, b):
    out = dict(a)
    for k in ("jsonld_events", "ical", "dates_in_text", "embedded_data_events", "img_posters"):
        out[k] = max(a[k], b[k])
    out["text_chars"] = max(a["text_chars"], b["text_chars"])
    t = dict(a["tickets"])
    for k, v in b["tickets"].items():
        t[k] = max(t.get(k, 0), v)
    out["tickets"] = t
    out["platform"] = sorted(set(a["platform"]) | set(b["platform"]))
    return out


def pick_events_link(base, html):
    host = urllib.parse.urlparse(base).netloc.replace("www.", "")
    best = None
    for href in EVENTS_LINK.findall(html):
        u = urllib.parse.urljoin(base, href)
        p = urllib.parse.urlparse(u)
        if p.scheme not in ("http", "https") or p.netloc.replace("www.", "") != host:
            continue
        if re.search(r"\.(jpg|png|pdf|css|js)$|/feed|wp-json|/tag/|/category/|privacy|terms|cookie", u, re.I):
            continue
        path = p.path.rstrip("/").lower()
        score = 0 if re.search(r"what-?s-?on|whatson|/events?$|listings|gigs|/shows$|programme|calendar|fixtures|mass-times", path) else 1
        score += path.count("/")  # prefer shallow listing pages over single events
        if best is None or score < best[0]:
            best = (score, u)
    return best[1] if best else None


def tribe_api(base):
    p = urllib.parse.urlparse(base)
    status, _, body = fetch(f"{p.scheme}://{p.netloc}/wp-json/tribe/events/v1/events?per_page=5", timeout=15)
    if status == 200 and body.startswith("{"):
        try:
            return len(json.loads(body).get("events", []))
        except ValueError:
            return 0
    return 0


def classify(v, sig, status, tribe, ev_url):
    t = sig["tickets"]
    ticket_links = sum(t.values())
    if status == 0 or status >= 400 or "cloudflare-challenge" in sig["platform"]:
        return "E", 0, (f"home page fetch failed (HTTP {status})" if status != 200 else "bot challenge page")
    if sig["jsonld_events"] >= 3:
        return "A", 100 + min(sig["jsonld_events"], 50), f"{sig['jsonld_events']} JSON-LD Event objects"
    if tribe:
        return "A", 95, "WordPress The Events Calendar REST API"
    if sig["ical"]:
        return "A", 90, "iCal feed"
    if sig["embedded_data_events"] >= 3:
        return "A", 85, f"Next/Nuxt page data with {sig['embedded_data_events']} event dates"
    if sig["dates_in_text"] >= 8 or (ticket_links >= 5 and sig["dates_in_text"] >= 3):
        return "B", 60 + min(sig["dates_in_text"], 30), f"{sig['dates_in_text']} dates in server HTML" + (f", {ticket_links} ticket links" if ticket_links else "")
    if ticket_links >= 3:
        return "B", 55, f"{ticket_links} ticket links ({', '.join(t)})"
    if sig["jsonld_events"]:
        return "B", 52, f"{sig['jsonld_events']} JSON-LD Event object(s)"
    if ev_url and sig["dates_in_text"] < 3 and not sig["img_posters"]:
        return "C", 40, "events page exists but its HTML has almost no dates: loaded by JS, needs its JSON API or a headless browser"
    if "wix" in sig["platform"] and sig["img_posters"]:
        return "D", 20, "event info in poster images"
    if sig["text_chars"] < 1500 or {"nextjs", "nuxt"} & set(sig["platform"]):
        return "C", 35, "little server-rendered content: JS app, needs its API or a headless browser"
    if sig["dates_in_text"] >= 2:
        return "C", 30, f"only {sig['dates_in_text']} dates in HTML: likely JS-loaded or prose"
    if sig["img_posters"]:
        return "D", 20, "event info in poster images"
    return "D", 15, "no machine-readable events found: prose or images, needs LLM or manual"


def survey(v):
    status, final, html = fetch(v["url"])
    sig = signals(html)
    ev_url = pick_events_link(final, html) if status == 200 else None
    ev_status = None
    if ev_url and ev_url.rstrip("/") != final.rstrip("/"):
        ev_status, ev_final, ev_html = fetch(ev_url)
        if ev_status == 200:
            sig = merge(sig, signals(ev_html))
            ev_url = ev_final
    tribe = tribe_api(final) if "wordpress" in sig["platform"] else 0
    tier, score, why = classify(v, sig, status, tribe, ev_url)
    return {**v, "home_status": status, "final_url": final, "events_url": ev_url, "events_status": ev_status,
            "tribe_events": tribe, "signals": sig, "tier": tier, "score": score, "why": why}


def main():
    with open(sys.argv[1], newline="", encoding="utf-8") as f:
        venues = list(csv.DictReader(f, delimiter="\t"))
    with cf.ThreadPoolExecutor(8) as ex:
        results = list(ex.map(survey, venues))
    size_rank = {"big": 0, "mid": 1, "small": 2}
    results.sort(key=lambda r: (r["tier"], -r["score"], size_rank.get(r["size"], 3), r["name"]))
    json.dump(results, sys.stdout, indent=1, ensure_ascii=False)


if __name__ == "__main__":
    main()
