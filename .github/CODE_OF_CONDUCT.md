# Code of Conduct

## Why This Exists

`gotgbot` is an open-source library created and maintained by Paul (`@PaulSonOfLars`) alongside volunteer contributors and maintainers in their spare time. Most people who show up here—whether they are asking a question, reporting a bug, or opening a pull request—are trying to build something useful or help make the library better. This Code of Conduct exists to keep the project welcoming, practical, and respectful of everyone's time and effort.

At its core, we follow the [Go Community Code of Conduct](https://golang.org/conduct), along with a few project-specific standards around engineering quality, security, and the use of AI tools.

---

## 1. Community Standards

Open-source collaboration works best when people treat each other like colleagues rather than anonymous usernames.

### What We Expect

- **Be patient and constructive:** Everyone starts somewhere. If someone asks a basic question or misses an edge case in a PR, point them in the right direction without talking down to them. In code reviews, critique the code, not the person.
- **Assume good faith:** Contributors and maintainers work across different time zones, jobs, and schedules. A slow reply is almost always because someone is busy with life or work, not because they are ignoring you.
- **Do your own homework (don't expect spoon-feeding):** We're happy to help with genuine library issues, but we're not here to teach basic Go, write your bot for you, or debug unresearched errors. Read the compiler/runtime errors, check the docs and [samples](../samples), and try solving the problem yourself before asking.
- **Do a quick check before posting:** Before opening a new issue, take a minute to search existing [issues](https://github.com/PaulSonOfLars/gotgbot/issues) and check the [documentation](https://pkg.go.dev/github.com/PaulSonOfLars/gotgbot/v2). If you just have a general "how do I do X?" question rather than a bug report, please ask in the [Telegram support chat](https://t.me/GotgbotChat) so the issue tracker stays focused on bugs and features.
- **Give enough context to help:** If you hit a bug, share what you tried, what you expected, and a small snippet that reproduces it. Clear bug reports save everyone hours of back-and-forth.

### What Is Not Acceptable

- **Harassment or discrimination:** Personal attacks, insults, slurs, intimidation, or discrimination of any kind—whether in issues, PRs, comments, or direct messages.
- **Bad-faith behavior:** Trolling, deliberate derailment, or picking fights in review threads.
- **Sharing private information:** Posting someone else's personal details, private conversations, or credentials without their consent.
- **Spam and noise:** Flooding the repository with repetitive comments, bumping threads impatiently, or opening automated/low-effort issues and PRs.

---

## 2. Project Policies & Engineering Standards

To keep `gotgbot` reliable and easy to maintain, we ask all contributors to follow our [Contributing Guide](./CONTRIBUTING.md) and these practical ground rules:

- **Work against the `v2` branch:** Unless a maintainer asks otherwise, base your changes on and open pull requests against `v2`.
- **Don't hand-edit generated files:** Files matching `gen_*.go` are automatically generated from the Telegram Bot API specification. Hand-editing them causes merge conflicts and gets overwritten on the next update. If a generated type or method needs a fix, update the generator under `scripts/generate` and run `go generate`.
- **Keep tests and linters green:** Before pushing, run `./scripts/setup-hooks.sh` (or `golangci-lint`) and `go test ./...`. Clean formatting and passing tests make PR reviews much faster.
- **Document new public APIs:** If you add an exported function, method, or struct, write a clear Go doc comment explaining what it does and any non-obvious behavior.
- **Protect secrets and bot tokens:** Never paste live Telegram bot tokens, webhook secrets, API keys, or real user data into issues, pull requests, tests, or commit messages. Always redact tokens (for example, `os.Getenv("BOT_TOKEN")`). If you accidentally post a live token, revoke it immediately via `@BotFather`.

---

## 3. Strict Policy on the Use of AI Tools

AI coding assistants, LLMs, and automated agents can be helpful for exploring a codebase or drafting small snippets, but they also make it effortless to generate plausible-looking code, reviews, and bug reports that are subtly broken, untested, or completely fabricated. **AI-generated noise is treated as a serious drain on maintainer time.**

All AI-assisted contributions are subject to the following strict rules:

1. **Mandatory disclosure:** If you used an AI tool to write code, tests, documentation, or issue/PR descriptions, you **must** explicitly disclose it in the PR or issue description (including what was AI-assisted). Undisclosed AI-generated submissions may be closed without review.
2. **Full human ownership and comprehension:** Using an AI tool does not shift responsibility onto the maintainers. You must personally read, understand, and verify every single line you submit. If a maintainer asks why a change is written a certain way and you cannot explain it in your own words (or respond by pasting raw AI replies), the PR will be closed.
3. **Zero tolerance for unverified submissions:**
   - **For pull requests:** You must personally compile, lint (`./scripts/setup-hooks.sh` / `golangci-lint`), and run `go test ./...` and `go vet ./...` after your final edit. Never submit code because an AI assistant claimed it compiles or passes.
   - **For bug reports:** You must verify that the bug exists in the actual codebase and run the reproduction yourself. Filing issues with hallucinated file paths, nonexistent symbols, or unverified AI guesses is strictly prohibited.
4. **Hard ban on autonomous and bulk AI submissions:**
   - Autonomous agent PRs, automated issue-filing bots, mass-generated style/lint/doc rewrites, and AI-generated review comments are **strictly forbidden**.
   - Any "AI slop"—such as bloated, over-engineered diffs, irrelevant edits, or repetitive low-effort PRs—will be closed immediately and may result in a ban for repeat offenses.
5. **No offloading debugging onto maintainers:** Maintainers are not here to debug LLM output for you. If an AI-assisted PR introduces subtle race conditions, broken edge cases, or unnecessary abstractions, you are expected to fix them yourself or close the PR.
6. **Strict licensing and secret hygiene:** Do not submit AI-generated code that reproduces incompatibly licensed third-party code, and never feed live bot tokens, private keys, or confidential user data into public threads or external AI services.

---

## 4. Scope & Enforcement

These standards apply to all project spaces—GitHub issues, pull requests, code reviews, discussions, and community channels associated with `gotgbot`.

If you see or experience behavior that violates this Code of Conduct, please flag it to the repository maintainers via GitHub (for example, by reporting a comment or reaching out directly).

Maintainers take violations seriously and will respond proportionally depending on the situation—from a polite reminder or closing/locking a disruptive or unverified thread, up to temporarily or permanently banning repeat or severe offenders from the repository and community spaces.
