# Patched gopkg.in/yaml.v3 v3.0.1

Vendored copy of gopkg.in/yaml.v3 v3.0.1 (MIT / Apache-2.0, see LICENSE and NOTICE),
wired in through a `replace` directive in go.mod.

Changes:

1. `is_printable` in yamlprivateh.go treats 4-byte UTF-8 sequences
(U+10000..U+10FFFF, e.g. emoji and regional-indicator flags common in node names)
as printable, as YAML 1.2 §5.1 allows. Upstream emits them as `\UXXXXXXXX` escapes.
The escaped form is valid YAML and parses identically; the patch only improves readability.
2. `yaml_emitter_emit` in emitterc.go resets the internal event queue once all
   queued events have been processed. Upstream lets it grow for the whole
   document, which made a 500-node render allocate ~21 MB.

Test files were removed from the vendored copy.
