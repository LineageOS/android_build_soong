#!/usr/bin/env python
#
# Copyright (C) 2018 The Android Open Source Project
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
"""Generate API lists for non-SDK API enforcement."""
import argparse
from collections import defaultdict, namedtuple
import sys

# Names of flags recognized by the `hiddenapi` tool.
FLAG_SDK = 'sdk'
FLAG_UNSUPPORTED = 'unsupported'
FLAG_BLOCKED = 'blocked'
FLAG_MAX_TARGET_O = 'max-target-o'
FLAG_MAX_TARGET_P = 'max-target-p'
FLAG_MAX_TARGET_Q = 'max-target-q'
FLAG_MAX_TARGET_R = 'max-target-r'
FLAG_MAX_TARGET_S = 'max-target-s'
FLAG_CORE_PLATFORM_API = 'core-platform-api'
FLAG_PUBLIC_API = 'public-api'
FLAG_SYSTEM_API = 'system-api'
FLAG_TEST_API = 'test-api'

# List of all known flags.
FLAGS_API_LIST = [
    FLAG_SDK,
    FLAG_UNSUPPORTED,
    FLAG_BLOCKED,
    FLAG_MAX_TARGET_O,
    FLAG_MAX_TARGET_P,
    FLAG_MAX_TARGET_Q,
    FLAG_MAX_TARGET_R,
    FLAG_MAX_TARGET_S,
]
ALL_FLAGS = FLAGS_API_LIST + [
    FLAG_CORE_PLATFORM_API,
    FLAG_PUBLIC_API,
    FLAG_SYSTEM_API,
    FLAG_TEST_API,
]

FLAGS_API_LIST_SET = set(FLAGS_API_LIST)
ALL_FLAGS_SET = set(ALL_FLAGS)

# Option specified after one of FLAGS_API_LIST to indicate that
# only known and otherwise unassigned entries should be assign the
# given flag.
# For example, the max-target-P list is checked in as it was in P,
# but signatures have changes since then. The flag instructs this
# script to skip any entries which do not exist any more.
FLAG_IGNORE_CONFLICTS = 'ignore-conflicts'

# Option specified after one of FLAGS_API_LIST to express that all
# apis within a given set of packages should be assign the given flag.
FLAG_PACKAGES = 'packages'

# Option specified after one of FLAGS_API_LIST to indicate an extra
# tag that should be added to the matching APIs.
FLAG_TAG = 'tag'

# Member signatures used in serialization. These are considered public API
# despite being hidden.
SERIALIZATION_SUFFIXES = (
    '->readObject(Ljava/io/ObjectInputStream;)V',
    '->readObjectNoData()V',
    '->readResolve()Ljava/lang/Object;',
    '->serialVersionUID:J',
    '->serialPersistentFields:[Ljava/io/ObjectStreamField;',
    '->writeObject(Ljava/io/ObjectOutputStream;)V',
    '->writeReplace()Ljava/lang/Object;',
)

# Predicates to be used with filter_apis.
HAS_NO_API_LIST_ASSIGNED = \
    lambda api, flags: FLAGS_API_LIST_SET.isdisjoint(flags)

IS_SERIALIZATION = lambda api, flags: api.endswith(SERIALIZATION_SUFFIXES)


class StoreOrderedOptions(argparse.Action):
    """An argparse action that stores a number of option arguments in the order

    that they were specified.
    """

    def __call__(self, parser, args, values, option_string=None):
        items = getattr(args, self.dest, None)
        if items is None:
            items = []
        items.append([option_string.lstrip('-'), values])
        setattr(args, self.dest, items)


def get_args():
    """Parses command line arguments.

    Returns:
        Namespace: dictionary of parsed arguments
    """
    parser = argparse.ArgumentParser()
    parser.add_argument('--output', required=True)
    parser.add_argument(
        '--csv',
        nargs='*',
        default=[],
        metavar='CSV_FILE',
        help='CSV files to be merged into output')

    for flag in ALL_FLAGS:
        parser.add_argument(
            '--' + flag,
            dest='ordered_flags',
            metavar='TXT_FILE',
            action=StoreOrderedOptions,
            help='lists of entries with flag "' + flag + '"')
    parser.add_argument(
        '--' + FLAG_IGNORE_CONFLICTS,
        dest='ordered_flags',
        nargs=0,
        action=StoreOrderedOptions,
        help='Indicates that only known and otherwise unassigned '
        'entries should be assign the given flag. Must follow a list of '
        'entries and applies to the preceding such list.')
    parser.add_argument(
        '--' + FLAG_PACKAGES,
        dest='ordered_flags',
        nargs=0,
        action=StoreOrderedOptions,
        help='Indicates that the previous list of entries '
        'is a list of packages. All members in those packages will be given '
        'the flag. Must follow a list of entries and applies to the preceding '
        'such list.')
    parser.add_argument(
        '--' + FLAG_TAG,
        dest='ordered_flags',
        nargs=1,
        action=StoreOrderedOptions,
        help='Adds an extra tag to the previous list of entries. '
        'Must follow a list of entries and applies to the preceding such list.')

    return parser.parse_args()


def read_lines(filename):
    """Reads entire file and return it as a list of lines.

    Lines which begin with a hash are ignored.

    Args:
        filename (string): Path to the file to read from.

    Returns:
        Lines of the file as a list of string.
    """
    with open(filename, 'r') as f:
        return {line.strip() for line in f if not line.startswith('#')}


def write_lines(filename, lines):
    """Writes list of lines into a file, overwriting the file if it exists.

    Args:
        filename (string): Path to the file to be writing into.
        lines (list): List of strings to write into the file.
    """
    with open(filename, 'w') as f:
        f.write('\n'.join(lines))
        f.write('\n')


class FlagsDict:

    def __init__(self):
        self._dict_keyset = set()
        self._dict = defaultdict(set)

    def _check_entries_set(self, keys_subset, source):
        assert isinstance(keys_subset, set)
        assert keys_subset.issubset(self._dict_keyset), (
            'Error: {} specifies signatures not present in code:\n'
            '{}'
            'Please visit go/hiddenapi for more information.').format(
                source, ''.join(
                    ['  ' + str(x) + '\n' for x in
                     keys_subset - self._dict_keyset]))

    def _check_flags_set(self, flags_subset, source):
        assert isinstance(flags_subset, set)
        assert flags_subset.issubset(ALL_FLAGS_SET), (
            'Error processing: {}\n'
            'The following flags were not recognized: \n'
            '{}\n'
            'Please visit go/hiddenapi for more information.').format(
                source, '\n'.join(flags_subset - ALL_FLAGS_SET))

    def filter_apis(self, filter_fn):
        """Returns APIs which match a given predicate.

        This is a helper function which allows to filter on both signatures
        (keys) and
        flags (values). The built-in filter() invokes the lambda only with
        dict's keys.

        Args:
            filter_fn : Function which takes two arguments (signature/flags) and
              returns a boolean.

        Returns:
            A set of APIs which match the predicate.
        """
        return {x for x, flags in self._dict.items() if filter_fn(x, flags)}

    def get_valid_subset_of_unassigned_apis(self, api_subset):
        """Sanitizes a key set input to only include keys which exist in the

        dictionary and have not been assigned any API list flags.

        Args:
            entries_subset (set/list): Key set to be sanitized.

        Returns:
            Sanitized key set.
        """
        assert isinstance(api_subset, set)
        dict_keyset = self._dict_keyset
        target_dict = self._dict
        return {
            x for x in api_subset
            if x in dict_keyset and not FLAGS_API_LIST_SET.intersection(target_dict[x])
        }

    def generate_csv(self):
        """Constructs CSV entries from a dictionary.

        Old versions of flags are used to generate the file.

        Returns:
            List of lines comprising a CSV file. See "parse_and_merge_csv" for
            format description.
        """
        lines = [
            api + ',' + ','.join(sorted(flags)) if flags else api
            for api, flags in self._dict.items()
        ]
        lines.sort()
        return lines

    def parse_and_merge_csv(self, csv_lines, source='<unknown>'):
        """Parses CSV entries and merges them into a given dictionary.

        The expected CSV format is:
            <api signature>,<flag1>,<flag2>,...,<flagN>

        Args:
            csv_lines (list of strings): Lines read from a CSV file.
            source (string): Origin of `csv_lines`. Will be printed in error
              messages.
        Throws: AssertionError if parsed flags are invalid.
        """
        dict_keyset = self._dict_keyset
        target_dict = self._dict
        csv_flags = set()

        for line in csv_lines:
            if not line:
                continue
            csv = line.split(',')
            api = csv[0]
            dict_keyset.add(api)
            flags = csv[1:]
            if flags:
                csv_flags.update(flags)
                entry_flags = target_dict[api]
                entry_flags.update(flags)
                if (FLAG_PUBLIC_API in entry_flags) or (FLAG_SYSTEM_API in entry_flags):
                    entry_flags.add(FLAG_SDK)
            else:
                _ = target_dict[api]

        self._check_flags_set(csv_flags, source)

    def assign_flag(self, flag, apis, source='<unknown>', tag=None):
        """Assigns a flag to given subset of entries.

        Args:
            flag (string): One of ALL_FLAGS.
            apis (set): Subset of APIs to receive the flag.
            source (string): Origin of `entries_subset`. Will be printed in
              error messages.
        Throws: AssertionError if parsed API signatures of flags are invalid.
        """
        # Check that all APIs exist in the dict.
        self._check_entries_set(apis, source)

        # Check that the flag is known.
        self._check_flags_set({flag}, source)

        # Iterate over the API subset, find each entry in dict and assign the
        # flag to it.
        target_dict = self._dict
        if tag:
            for api in apis:
                entry = target_dict[api]
                entry.add(flag)
                entry.add(tag)
        else:
            for api in apis:
                target_dict[api].add(flag)


FlagFile = namedtuple('FlagFile',
                      ('flag', 'file', 'ignore_conflicts', 'packages', 'tag'))


def parse_ordered_flags(ordered_flags):
    r = []
    currentflag, file, ignore_conflicts, packages, tag = None, None, False, \
        False, None
    for flag_value in ordered_flags:
        flag, value = flag_value[0], flag_value[1]
        if flag in ALL_FLAGS_SET:
            if currentflag:
                r.append(
                    FlagFile(currentflag, file, ignore_conflicts, packages,
                             tag))
                ignore_conflicts, packages, tag = False, False, None
            currentflag = flag
            file = value
        else:
            if currentflag is None:
                raise argparse.ArgumentError( #pylint: disable=no-value-for-parameter
                    '--%s is only allowed after one of %s' %
                    (flag, ' '.join(['--%s' % f for f in ALL_FLAGS_SET])))
            if flag == FLAG_IGNORE_CONFLICTS:
                ignore_conflicts = True
            elif flag == FLAG_PACKAGES:
                packages = True
            elif flag == FLAG_TAG:
                tag = value[0]

    if currentflag:
        r.append(FlagFile(currentflag, file, ignore_conflicts, packages, tag))
    return r


def main(argv): #pylint: disable=unused-argument
    # Parse arguments.
    args = vars(get_args())
    flagfiles = parse_ordered_flags(args['ordered_flags'] or [])

    # Initialize API->flags dictionary.
    flags = FlagsDict()

    # Merge input CSV files into the dictionary.
    # Do this first because CSV files produced by parsing API stubs will
    # contain the full set of APIs. Subsequent additions from text files
    # will be able to detect invalid entries, and/or filter all as-yet
    # unassigned entries.
    for filename in args['csv']:
        flags.parse_and_merge_csv(read_lines(filename), filename)

    # Combine inputs which do not require any particular order.
    # (1) Assign serialization API to SDK.
    flags.assign_flag(FLAG_SDK, flags.filter_apis(IS_SERIALIZATION))

    # (2) Merge text files with a known flag into the dictionary.
    for info in flagfiles:
        if (not info.ignore_conflicts) and (not info.packages):
            flags.assign_flag(info.flag, read_lines(info.file), info.file,
                              info.tag)

    # Merge text files where conflicts should be ignored.
    # This will only assign the given flag if:
    # (a) the entry exists, and
    # (b) it has not been assigned any other flag.
    # Because of (b), this must run after all strict assignments have been
    # performed.
    for info in flagfiles:
        if info.ignore_conflicts:
            valid_entries = flags.get_valid_subset_of_unassigned_apis(
                read_lines(info.file))
            flags.assign_flag(info.flag, valid_entries, filename, info.tag) #pylint: disable=undefined-loop-variable

    # All members in the specified packages will be assigned the appropriate
    # flag.
    for info in flagfiles:
        if info.packages:
            packages_needing_list = {p.replace('.', '/') for p in read_lines(info.file)}
            valid_entries = set()
            for sig in flags._dict_keyset:
                if not flags._dict[sig]:
                    idx = sig.find(';->')
                    class_part = sig[1:idx if idx != -1 else len(sig)]
                    slash_idx = class_part.rfind('/')
                    pkg = class_part[:slash_idx] if slash_idx != -1 else ''
                    if pkg in packages_needing_list:
                        valid_entries.add(sig)
            flags.assign_flag(info.flag, valid_entries, info.file, info.tag)

    # Mark all remaining entries as blocked.
    flags.assign_flag(FLAG_BLOCKED, flags.filter_apis(HAS_NO_API_LIST_ASSIGNED))

    # Write output.
    write_lines(args['output'], flags.generate_csv())


if __name__ == '__main__':
    main(sys.argv)
