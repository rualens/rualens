#!/usr/bin/env python3
"""Generate synthetic DMARC aggregate reports for demos and development.

Writes a zip archive with one report per receiver, domain and day, which can
be imported with the Import reports dialog. Only reserved example domains and
documentation IP ranges (RFC 5737 / RFC 3849) are used.

    scripts/generate-sample-reports.py --days 60 --out sample-reports.zip
"""

import argparse
import datetime as dt
import random
import zipfile
from xml.sax.saxutils import escape

DOMAINS = ["example.com", "example.org"]
RECEIVERS = [
    ("google.com", "noreply-dmarc-support@google.com", 1.0),
    ("Outlook.com", "dmarcreport@microsoft.com", 0.6),
    ("Yahoo", "dmarchelp@yahooinc.com", 0.25),
]

# (name, IPs, base daily volume, share DKIM aligned, share SPF aligned)
SENDERS = [
    ("mail servers", ["192.0.2.10", "192.0.2.11"], 900, 0.995, 0.99),
    ("newsletter provider", ["198.51.100.20", "198.51.100.21"], 350, 0.97, 0.0),
    ("forwarders", ["203.0.113.30", "2001:db8::30"], 40, 0.7, 0.0),
    ("unauthorized", ["203.0.113.66", "203.0.113.67", "198.51.100.99"], 25, 0.0, 0.0),
]


def record(ip: str, count: int, domain: str, dkim: bool, spf: bool) -> str:
    dkim_res = "pass" if dkim else "fail"
    spf_res = "pass" if spf else "fail"
    envelope = domain if spf else "bounce.example.net"
    # The published policy is p=reject: mail failing both is rejected.
    disposition = "none" if dkim or spf else "reject"
    return f"""  <record>
    <row>
      <source_ip>{ip}</source_ip>
      <count>{count}</count>
      <policy_evaluated><disposition>{disposition}</disposition><dkim>{dkim_res}</dkim><spf>{spf_res}</spf></policy_evaluated>
    </row>
    <identifiers><header_from>{domain}</header_from><envelope_from>{envelope}</envelope_from></identifiers>
    <auth_results>
      <dkim><domain>{domain if dkim else "example.net"}</domain><selector>s1</selector><result>{dkim_res}</result></dkim>
      <spf><domain>{envelope}</domain><result>{"pass" if spf else "softfail"}</result></spf>
    </auth_results>
  </record>"""


def report(receiver, domain: str, day: dt.date, seq: int, rng: random.Random) -> str:
    org, email, share = receiver
    begin = int(dt.datetime.combine(day, dt.time(), dt.timezone.utc).timestamp())
    rows = []
    for _, ips, volume, dkim_rate, spf_rate in SENDERS:
        for ip in ips:
            total = int(volume * share / len(ips) * rng.uniform(0.6, 1.4) * (0.6 if day.weekday() >= 5 else 1))
            if total == 0:
                continue
            # Split the volume by authentication outcome.
            for dkim, spf in ((True, True), (True, False), (False, True), (False, False)):
                p = (dkim_rate if dkim else 1 - dkim_rate) * (spf_rate if spf else 1 - spf_rate)
                count = round(total * p)
                if count:
                    rows.append(record(ip, count, domain, dkim, spf))
    return f"""<?xml version="1.0" encoding="UTF-8"?>
<feedback>
  <report_metadata>
    <org_name>{escape(org)}</org_name>
    <email>{escape(email)}</email>
    <report_id>sample-{org.lower()}-{domain}-{day.isoformat()}-{seq}</report_id>
    <date_range><begin>{begin}</begin><end>{begin + 86399}</end></date_range>
  </report_metadata>
  <policy_published>
    <domain>{domain}</domain><adkim>r</adkim><aspf>r</aspf><p>reject</p><sp>reject</sp><pct>100</pct>
  </policy_published>
{chr(10).join(rows)}
</feedback>
"""


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--days", type=int, default=60, help="number of days ending yesterday (default 60)")
    ap.add_argument("--out", default="sample-reports.zip", help="output zip file")
    ap.add_argument("--seed", type=int, default=7, help="random seed for reproducible output")
    args = ap.parse_args()

    rng = random.Random(args.seed)
    today = dt.datetime.now(dt.timezone.utc).date()
    n = 0
    with zipfile.ZipFile(args.out, "w", zipfile.ZIP_DEFLATED) as zf:
        for i in range(args.days, 0, -1):
            day = today - dt.timedelta(days=i)
            for domain in DOMAINS:
                for receiver in RECEIVERS:
                    n += 1
                    zf.writestr(f"{receiver[0]}!{domain}!{day.isoformat()}.xml", report(receiver, domain, day, n, rng))
    print(f"wrote {n} reports to {args.out}")


if __name__ == "__main__":
    main()
