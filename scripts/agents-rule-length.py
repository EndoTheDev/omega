# Rule-length check for AGENTS.md: one rule per line, at most 50 words per rule.
# Usage: python scripts/agents-rule-length.py [AGENTS.md] [--max 50]
# A rule is a top-level "- " bullet. Fenced code and table rows are skipped.
# The word count includes the bold lead-in.
# Exit 0 when each rule is within the limit, 1 when a rule is above it (one
# line per rule), 2 when the path or the arguments are unusable.
import sys

DEFAULT_MAX = 50
USAGE = "usage: agents-rule-length.py [AGENTS.md] [--max 50]"


def fail(message):
    sys.stderr.write("agents-rule-length: %s\n" % message)
    return 2


def parse_args(argv):
    """Return (path, limit), or (None, None) when the arguments are unusable."""
    path = None
    limit = DEFAULT_MAX
    i = 0
    while i < len(argv):
        arg = argv[i]
        if arg == "--max":
            if i + 1 >= len(argv):
                return None, None
            value = argv[i + 1]
            i += 2
        elif arg.startswith("--max="):
            value = arg.split("=", 1)[1]
            i += 1
        elif path is None:
            path = arg
            i += 1
            continue
        else:
            return None, None
        try:
            limit = int(value)
        except ValueError:
            return None, None
    return path or "AGENTS.md", limit


def check(lines, limit):
    """Return (rule count, [(line number, word count, head)] above the limit)."""
    bad = []
    count = 0
    in_fence = False
    for number, line in enumerate(lines, 1):
        text = line.rstrip("\n")
        if text.startswith("```"):
            in_fence = not in_fence
            continue
        if in_fence or text.startswith("|"):
            continue
        if not text.startswith("- "):
            continue
        count += 1
        words = text[2:].split()
        if len(words) > limit:
            bad.append((number, len(words), " ".join(words)[:60]))
    return count, bad


def main(argv):
    path, limit = parse_args(argv)
    if path is None:
        return fail("bad arguments - " + USAGE)
    if limit < 1:
        return fail("--max takes a positive number - " + USAGE)
    try:
        with open(path, encoding="utf-8") as handle:
            lines = handle.readlines()
    except (OSError, UnicodeDecodeError) as exc:
        reason = getattr(exc, "strerror", None) or str(exc)
        return fail("cannot read %s: %s" % (path, reason))
    count, bad = check(lines, limit)
    for number, words, head in bad:
        print("%s:%d: %d words (limit %d): %s..." % (path, number, words, limit, head))
    print("agents-rule-length: %d rules, %d above the limit of %d words" % (count, len(bad), limit))
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
