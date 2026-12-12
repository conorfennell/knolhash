#!/usr/bin/env python3
"""Turn survey output into the ranked venue file, applying hand-checked corrections.

Usage: python3 -I amarach/rank.py amarach/venues-survey.json > amarach/venues-ranked.tsv

Rank = easiest first: tier (A..E), then size (big first), then survey score.
"""
import json
import sys

TIERS = {
    "A": "structured feed (iCal / JSON API / embedded data)",
    "B": "server HTML parser",
    "C": "JS-rendered: find its API or use headless browser",
    "D": "images or prose: LLM or hand-written schedule",
    "E": "blocked / broken URL: check by hand",
}

# Corrections after looking at the sites by hand (2026-12-12).
OVERRIDES = {
    "The Academy": ("A", None, "Next.js page data (103 event dates) plus 88 Ticketmaster links"),
    "Shamrock Rovers (Tallaght Stadium)": ("A", "webcal://www.shamrockrovers.ie/calendar/first-team.ics", "first-team fixtures iCal feed"),
    "Christ Church Cathedral": ("A", "https://christchurchcathedral.ie/wp-json/tribe/events/v1/events", "WordPress The Events Calendar REST API + iCal"),
    "National Stadium": ("B", "https://www.thenationalstadium.ie", "Ticketmaster links carry name + date (13 parse); others use /artist/ links. Ticketmaster venue id 198253"),
    "3Arena": ("C", "https://3arena.ie/events?sort=upcoming&type=all", "events loaded by JS: no dates in HTML; find its JSON endpoint"),
    "Convention Centre Dublin": ("C", None, "no events page found automatically: mostly conferences, check by hand"),
    "Islamic Foundation of Ireland": ("B", "https://islamicfoundation.ie/news/", "seasonal 'Friday Prayers' news post, URL changes each season: find newest post, regex the times"),
    "St Agnes' Parish Crumlin": ("D", "https://www.crumlinparish.ie/home-page-tabs/mass-times/", "mass times written as prose plus dated exceptions"),
    "Transport Club Crumlin": ("D", "https://www.transportclubcrumlin.com", "dates only in poster images (still showing October); opening hours in text"),
    "The Cobblestone": ("D", None, "nightly trad sessions: a recurring schedule, little dated content"),
    "axis Ballymun": ("C", None, "near-empty HTML: JS app or redirect, check by hand"),
    "Pepper Canister Church": ("C", None, "near-empty HTML: JS app or redirect, check by hand"),
    "Bohemians (Dalymount Park)": ("E", None, "rejected our fetch: check by hand"),
    "Civic Theatre Tallaght": ("E", None, "rejected our fetch: check by hand"),
    "EPIC The Irish Emigration Museum": ("E", None, "rejected our fetch: check by hand"),
    "Shelbourne FC (Tolka Park)": ("E", None, "rejected our fetch: check by hand"),
    "Islamic Cultural Centre Clonskeagh": ("E", None, "timed out: check by hand"),
    "Hugh Lane Gallery": ("E", None, "HTTP 403 bot protection"),
    "Bello Bar": ("E", None, "domain does not resolve: real URL needed"),
    "The Complex": ("E", None, "404 at guessed URL: real URL needed"),
}

SIZE = {"big": 0, "mid": 1, "small": 2}


def main():
    rows = json.load(open(sys.argv[1], encoding="utf-8"))
    out = []
    for r in rows:
        tier, ev, why = r["tier"], r["events_url"], r["why"]
        if r["name"] in OVERRIDES:
            o_tier, o_ev, why = OVERRIDES[r["name"]]
            tier, ev = o_tier, o_ev or ev
        tickets = ",".join(f"{k}:{v}" for k, v in r["signals"]["tickets"].items())
        out.append((tier, SIZE.get(r["size"], 3), -r["score"], r["name"], {
            "tier": tier, "method": TIERS[tier], "name": r["name"], "district": r["district"],
            "kind": r["kind"], "size": r["size"], "url": r["url"], "events_url": ev or "",
            "platform": ",".join(r["signals"]["platform"]), "dates_in_html": r["signals"]["dates_in_text"],
            "ticket_links": tickets, "why": why,
        }))
    out.sort(key=lambda t: t[:4])
    cols = ["rank", "tier", "method", "name", "district", "kind", "size", "url", "events_url",
            "platform", "dates_in_html", "ticket_links", "why"]
    print("\t".join(cols))
    for i, t in enumerate(out, 1):
        d = {"rank": i, **t[4]}
        print("\t".join(str(d[c]).replace("\t", " ") for c in cols))


if __name__ == "__main__":
    main()
