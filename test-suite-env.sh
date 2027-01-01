#!/bin/sh
# SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
# SPDX-License-Identifier: Apache-2.0
#
# Run both modules with one suite setting at a time. Pass settings as
# arguments to repeat selected runs, e.g. ./test-suite-env.sh PBT_V=true.
set -eu
cd "$(dirname "$0")"
unset PBT_CHECKS PBT_SEED PBT_BUDGET PBT_STARTSIZE PBT_MAXSIZE PBT_SEARCHSTEPS \
    PBT_SHRINKTIME PBT_FAILURES PBT_NOSAVE PBT_V PBT_MUTANTS

if [ "$#" -eq 0 ]; then
    set -- PBT_V=true \
        PBT_CHECKS=1 PBT_CHECKS=10 PBT_CHECKS=1000 \
        PBT_STARTSIZE=0 PBT_STARTSIZE=5 PBT_STARTSIZE=42 \
        PBT_MAXSIZE=1 PBT_MAXSIZE=10 PBT_MAXSIZE=50 PBT_MAXSIZE=200 \
        PBT_SEARCHSTEPS=1 PBT_SEARCHSTEPS=10 PBT_SEARCHSTEPS=2000 \
        PBT_FAILURES=2 PBT_FAILURES=5 PBT_SEED=1 PBT_SEED=2 \
        PBT_BUDGET=1ns PBT_BUDGET=1ms PBT_BUDGET=1s PBT_BUDGET=1m \
        PBT_SHRINKTIME=0 PBT_SHRINKTIME=1ms PBT_SHRINKTIME=1s \
        PBT_NOSAVE=true
fi

for setting do
    for module in . examples; do
        echo "=== $module: $setting"
        (cd "$module" && export "$setting" && go test -count=1 ./...)
    done
done
