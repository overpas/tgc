from __future__ import annotations

import json
import re
from dataclasses import dataclass

from command import run


OWNER = "overpas"
NAME = "tgc"
REPO = f"{OWNER}/{NAME}"
URL = f"https://github.com/{REPO}.git"

READY = "agent:ready"
WORKING = "agent:working"
DECISION = "agent:needs-decision"
REVIEW = "needs-review"
HANDLE = "/handle"

FAILED_CHECKS = {"FAILURE", "TIMED_OUT", "STARTUP_FAILURE", "ERROR"}

OPEN_ISSUES = """
query($owner: String!, $name: String!, $endCursor: String) {
  repository(owner: $owner, name: $name) {
    issues(states: OPEN, first: 100, after: $endCursor, orderBy: {field: CREATED_AT, direction: ASC}) {
      pageInfo { hasNextPage endCursor }
      nodes {
        number title createdAt author { login }
        labels(first: 50) { nodes { name } }
        closedByPullRequestsReferences(first: 10, includeClosedPrs: false) { nodes { number state } }
      }
    }
  }
}
"""

ISSUE_TEXT = """
query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    issue(number: $number) { title body author { login } editor { login } lastEditedAt }
  }
}
"""


@dataclass(frozen=True)
class Issue:
    number: int
    title: str
    author: str
    created: str
    labels: frozenset[str] = frozenset()
    pulls: tuple[int, ...] = ()


@dataclass(frozen=True)
class Event:
    author: str
    created: str
    body: str = ""


@dataclass(frozen=True)
class Details:
    title: str
    body: str
    author: str
    changes: tuple[Event, ...] = ()
    comments: tuple[Event, ...] = ()
    approvals: tuple[Event, ...] = ()


@dataclass(frozen=True)
class PullRequest:
    number: int
    head: str
    conflict: bool = False
    failed: bool = False


def branch(number: int) -> str:
    return f"issue-{number}"


def login(user: dict | None) -> str:
    return (user or {}).get("login") or ""


class GitHub:
    def query(self, text: str, *arguments: str) -> str:
        return run("gh", "api", "graphql", "-f", f"query={text}", "-f", f"owner={OWNER}", "-f", f"name={NAME}", *arguments)

    def pages(self, path: str) -> list[dict]:
        pages = json.loads(run("gh", "api", "--paginate", "--slurp", f"repos/{REPO}/{path}?per_page=100"))
        return [item for page in pages for item in page]

    def open_issues(self) -> list[Issue]:
        pages = json.loads(self.query(OPEN_ISSUES, "--paginate", "--slurp"))
        return [
            Issue(
                number=node["number"],
                title=node["title"],
                author=login(node["author"]),
                created=node["createdAt"],
                labels=frozenset(label["name"] for label in node["labels"]["nodes"]),
                pulls=tuple(
                    pull["number"] for pull in node["closedByPullRequestsReferences"]["nodes"] if pull["state"] == "OPEN"
                ),
            )
            for page in pages
            for node in page["data"]["repository"]["issues"]["nodes"]
        ]

    def details(self, number: int) -> Details:
        issue = json.loads(self.query(ISSUE_TEXT, "-F", f"number={number}"))["data"]["repository"]["issue"]
        events = self.pages(f"issues/{number}/events")
        comments = self.pages(f"issues/{number}/comments")
        changes = [Event(login(event["actor"]), event["created_at"]) for event in events if event["event"] == "renamed"]
        if issue["lastEditedAt"]:
            changes.append(Event(login(issue["editor"]), issue["lastEditedAt"]))
        return Details(
            title=issue["title"],
            body=issue["body"],
            author=login(issue["author"]),
            changes=tuple(changes),
            comments=tuple(Event(login(item["user"]), item["created_at"], item["body"] or "") for item in comments),
            approvals=tuple(
                Event(login(event["actor"]), event["created_at"])
                for event in events
                if event["event"] == "labeled" and event["label"]["name"] == READY
            ),
        )

    def label(self, number: int, add: tuple[str, ...] = (), remove: tuple[str, ...] = ()) -> None:
        arguments = [f"--add-label={','.join(add)}"] if add else []
        arguments += [f"--remove-label={','.join(remove)}"] if remove else []
        run("gh", "issue", "edit", str(number), "--repo", REPO, *arguments)

    def loop_pulls(self) -> dict[int, PullRequest]:
        fields = "number,headRefName,headRefOid,author,isCrossRepository,mergeable,statusCheckRollup"
        listed = json.loads(run("gh", "pr", "list", "--repo", REPO, "--state", "open", "--limit", "200", "--json", fields))
        pulls = {}
        for pull in listed:
            match = re.fullmatch(r"issue-(\d+)", pull["headRefName"])
            if not match or pull["isCrossRepository"] or login(pull["author"]) != OWNER:
                continue
            results = {check.get("conclusion") or check.get("state") for check in pull["statusCheckRollup"]}
            pulls[int(match.group(1))] = PullRequest(
                number=pull["number"],
                head=pull["headRefOid"],
                conflict=pull["mergeable"] == "CONFLICTING",
                failed=bool(results & FAILED_CHECKS),
            )
        return pulls

    def merged_pull(self, number: int) -> int | None:
        listed = json.loads(
            run("gh", "pr", "list", "--repo", REPO, "--state", "merged", "--head", branch(number), "--json", "number,isCrossRepository")
        )
        return next((pull["number"] for pull in listed if not pull["isCrossRepository"]), None)
