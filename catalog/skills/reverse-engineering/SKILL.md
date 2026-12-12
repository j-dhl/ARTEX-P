---
name: reverse-engineering
description: Triage binaries, mobile packages, WebAssembly and EVM smart contracts with reverse_engineer_any, then record assets and confirmed findings in ARTEX.
---

# Reverse engineering with ARTEX

Use when the task involves a file, package, firmware blob, WebAssembly module, EVM bytecode or a deployed contract address. `reverse_engineer_any` is static triage: it never executes the sample and never decompiles. Treat its output as facts plus leads, and turn leads into facts before you report them.

## 1. Pick the input

| You have | Call |
|---|---|
| A file in the task workspace | `path` |
| Hex bytecode (from a block explorer, a trace, a pasted blob) | `bytecode` |
| A contract address | `address` + `rpc_url` (or `ETH_RPC_URL` set in the task) |
| A hex dump saved as a text file | `path` (treated as EVM bytecode) |

Live queries use the task egress proxy and fail closed. A SOCKS-only task proxy is refused, so switch the task to an HTTP(S) proxy or fetch the bytecode another way and pass `bytecode`.

## 2. Read the output in this order

**Native files and packages**
1. `binary.format`, `machine`, `bits`: confirms what you are really looking at. A `.jpg` that parses as PE is the finding.
2. `entropy` above 7.2, `upx_packed`, or one section far above its neighbours: packed or encrypted. Strings from a packed sample describe the unpacker, not the program. Say so, and do not draw conclusions from them.
3. `security`: missing NX, PIE/ASLR, RELRO, stack canary or CFG are hardening gaps. They matter for exploitability, not as vulnerabilities by themselves.
4. `imports` / `imported_symbols` / `suspicious_imports`: capability hints (process injection, hooks, download-and-execute, debugger checks). A hint is not proof of behaviour.
5. `strings.indicators`: URLs, IPs, emails, keys, tokens, paths, registry keys. Verify each before use: a match on `hex_256bit` may be a hash, a key or a constant.
6. Archives (`APK`, `JAR`, `IPA`): check `native_libs` and `interesting` (keystores, `.env`, `google-services.json`, properties files), then re-run on the interesting inner file after extracting it with Bash.

**EVM contracts**
1. `proxy`: EIP-1167 clones and EIP-1967/UUPS proxies hold no logic. Analyze `implementation_analysis`, and note who holds the upgrade authority (`admin` slot, `upgradeTo`) since that is the real trust assumption.
2. `functions` + `unknown_selectors`: every unknown selector is an undocumented entry point. Look it up in a signature database or the verified source before judging it.
3. `privileged_functions` and `risk_flags` are where to look first, not conclusions. `SELFDESTRUCT`, `DELEGATECALL`, `tx.origin`, `CREATE2` and call-before-store ordering each need a read of the surrounding disassembly (`max_instructions` up to the whole contract) to confirm reachability and access control.
4. `compiler_metadata.ipfs` / `solc`: the metadata hash identifies the exact source bundle, so fetch and compare it instead of guessing from bytecode.
5. `balance_wei`, `storage`: value at stake and current admin/implementation addresses. Pass `storage_slots` for owner or pause variables, and `block` to pin a historical state.

## 3. Record results in ARTEX

- **Assets**: call `insert_assets` for infrastructure the sample exposes, using the real field names: `type=service` + `url` for an HTTP endpoint found in strings, `type=subdomain` + `domain` for a hostname, `type=ip` + `ip` for an address (IPv4/IPv6 only). Only register what the sample genuinely references, and check `list_assets` first to avoid duplicates.
- **Findings**: call `report_finding` only for a confirmed issue (for example a hard-coded production credential, an unprotected `selfdestruct` path, an upgrade key held by an EOA). Put the exact tool output and the offsets or disassembly lines that prove it in `evidence`, and set severity from impact, not from the flag name. Run `list_findings` first so you do not file a duplicate.
- If `report_finding` or `insert_assets` answers that it needs a task context, do not retry. Put the same structured result in your reply so it can be handed to a task.
- A flag without a confirmed path is a lead. List it separately as "unverified" in the write-up.

## 4. Report

State for each conclusion: the input (hash or address and block), the tool field or disassembly offset that supports it, and what is still unverified. The `hashes.sha256` of a file and the `block` of a contract query make results reproducible. Use the `evidence-summary` skill for the final write-up when it is installed.
