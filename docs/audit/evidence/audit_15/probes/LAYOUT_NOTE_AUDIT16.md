# Audit 15 evidence layout correction during Audit 16

The four Go replay sources in this directory were supplied by the auditor as evidence. Their mixed package declarations made the repository-wide Go ./... package discovery fail. This was an audit artifact packaging problem, not a product source defect.

During audit 16, each original source was verified against the original audit_15/manifest.json SHA-256 before being moved unchanged from *.go to *.go.txt. A ZIP copy is also provided as audit15_go_probe_sources.zip. The historical audit report and manifest remain unchanged; audit 16 evidence records the original path, preserved path, and matching hash.

For replay, copy the chosen .go.txt file to a .go file in its documented isolated package or Go overlay. Do not put mixed-package replay source files loose under the product Go module. No product source, tests, configuration, or executable was changed by this correction.