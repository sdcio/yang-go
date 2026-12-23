#!/usr/bin/env python3
#
# Copyright 2026 Nokia
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#      http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

"""List the nodes that pyang finds in a set of modules.

The input has a line for each module: "implemented" or "import-only", a space
and the path of its file. The output has the schema path, kind and builtin type
of each node of the implemented modules, in the form of describe in
golden_test.go. What pyang reports as an error goes to the standard error.
"""
import os
import sys

from pyang import context, error, repository

KINDS = {
    "container", "list", "leaf", "leaf-list", "choice", "case", "anydata",
    "anyxml", "rpc", "action", "input", "output", "notification",
}


def module_name(node):
    module = node.i_module
    owner = module.search_one("belongs-to")
    return owner.arg if owner else module.arg


def builtin(node):
    """Follow the typedefs of a leaf or leaf-list to the builtin type."""
    type_ = node.search_one("type")
    while type_ is not None and getattr(type_, "i_typedef", None):
        type_ = type_.i_typedef.search_one("type")
    return "?" if type_ is None else type_.arg


def walk(node, path, module, implemented):
    if node.keyword not in KINDS:
        return
    name = module_name(node)
    if name not in implemented:  # pyang applies the augments of all modules
        return
    path += "/" + (node.arg or node.keyword if name == module else f"{name}:{node.arg or node.keyword}")
    line = f"{path} {node.keyword}"
    if node.keyword in ("leaf", "leaf-list"):
        line += " " + builtin(node)
    print(line)
    for child in getattr(node, "i_children", []):
        walk(child, path, name, implemented)


def name_of(path):
    return os.path.basename(path).removesuffix(".yang").split("@")[0]


def main():
    inputs = [line.split(" ", 1) for line in sys.stdin.read().splitlines()]
    directories = {os.path.dirname(path) for _, path in inputs}
    repo = repository.FileRepository(":".join(sorted(directories)), use_env=False)
    ctx = context.Context(repo)
    ctx.implicit_errors = True
    implemented = []
    # Pyang applies the augments of each revision of a module that it is given.
    # The older ones are only read if an import needs them.
    current = {name_of(path) for conformance, path in inputs if conformance == "implemented"}
    for conformance, path in inputs:
        if conformance != "implemented" and name_of(path) in current:
            continue
        with open(path, encoding="utf-8") as f:
            module = ctx.add_module(path, f.read())
        if module is None:
            print(f"{path}: not read", file=sys.stderr)
        elif conformance == "implemented":
            implemented.append(module)
    ctx.validate()
    for position, tag, args in ctx.errors:
        if error.is_error(error.err_level(tag)):
            print(f"{position}: {tag}: {error.err_to_str(tag, args)}", file=sys.stderr)
    names = {module.arg for module in implemented}
    for module in implemented:
        for child in module.i_children:
            walk(child, "", None, names)


main()
