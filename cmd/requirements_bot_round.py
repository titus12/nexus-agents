"""Retired compatibility entrypoint for the Multica requirements runner."""

import sys


def main() -> int:
    print(
        "The Multica requirements runner is retired. "
        "Existing task records remain available through read-only inspection."
    )
    return 2


if __name__ == "__main__":
    sys.exit(main())
