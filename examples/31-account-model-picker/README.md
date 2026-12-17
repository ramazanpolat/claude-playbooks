# 31 — a provider's own models in `/model`, from its account

```
cpb APPLY playbook.cpb --dry-run
cpb APPLY playbook.cpb
cpb SHOW ACCOUNT open              # Models: model = deepseek-v4-pro, opus_model = kimi-k3 (Kimi K3), …
                                   # Model picker: append: kimi-k3 (Kimi K3), deepseek-v4-pro (DeepSeek V4 Pro), …
cpb run --account open agent       # /model: GLM 5.3 (my pick), Kimi K3, DeepSeek V4 Pro, …
cpb EXPLAIN PLAYBOOK router-agent  # Model picker at launch: adds kimi-k3, deepseek-v4-pro, … from account open
```

A gateway account names its models in the slots (`opus_model`,
`sonnet_model`, …). Claude Code shows such a slot as the model id with a
line like "Custom Opus model", and the provider's other models are not in
the menu at all. `ADD MODEL` on the account fixes both:

- **Every launch on the account offers its rows**, whichever playbook runs
  and however the account was chosen: `--account`, the playbook's `USE
  ACCOUNT` list, or `DEFAULTS`. Nothing is written into a playbook; the
  launch passes `claude` one `--settings` with the picker.
- **A row for a slot's model names the slot.** `opus_model = 'kimi-k3'` with
  a `kimi-k3` row labelled `Kimi K3` shows "Kimi K3" (cpb sets
  `ANTHROPIC_DEFAULT_OPUS_MODEL_NAME`, and `_DESCRIPTION` from the row's
  description). Claude Code shows that model once, in the slot's row.
- **Order:** the playbook's own rows, then the account's, then the
  [DEFAULTS rows](../25-model-picker-defaults/) (only on Anthropic's own
  API). A model id appears once, from the first row that names it: here
  `agent`'s own `glm-5.3` row keeps its label.
- **Mode:** `ALTER ACCOUNT open SET model_picker.mode = 'only'` hides Claude
  Code's built-in rows on a launch whose playbook states no mode of its own.
  A playbook's own `'only'` still shows the account's rows: they are the
  models its requests can reach.

`SHOW CREATE ACCOUNT open` writes the rows back as `ADD MODEL` clauses of a
`CREATE OR REPLACE ACCOUNT`; `DROP MODEL '<id>'` removes one.

The router address is a stand-in (`auth = 'none'`, nothing listening); point
`base_url` and the credential at your own gateway. The
[accounts guide](../../docs/guides/accounts.md#the-providers-models-in-model)
has the rules.
