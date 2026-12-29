#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Ramazan Polat
# Phase 2 in the private arena mirror.  gentar/mirror.sh dispatch|status <sha>
# The program is gentar's (kit/mirror.sh); this hands over to it.
exec "$(dirname "$0")/run.sh" --mirror "$@"
