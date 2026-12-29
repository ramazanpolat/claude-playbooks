#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Ramazan Polat
# May this commit be released?  gentar/release-gate.sh <full commit sha>
# The program is gentar's (kit/release-gate.sh); this hands over to it.
exec "$(dirname "$0")/run.sh" --release-gate "$@"
