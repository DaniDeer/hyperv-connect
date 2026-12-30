# Shared Development Support

This package provides small technical primitives shared by
independent development tools.

| Component | Responsibility |
| --- | --- |
| `contracts.py` | Strict input and path validation |
| `repository.py` | Read-only Git and filesystem primitives |
| `evidence.py` | Bounded evidence acquisition and test evidence validation |
| `progress.py` | Console progress and terminal lifecycle |
| `tests/` | Shared primitive regressions |

The package has no dependency on either the
[qualification runner](../qualification/README.md) or
the [qualification cache](../qualification_cache/README.md).

Project-specific milestone orchestration, caching policy,
and configuration belong in their respective modules.

Console progress supports interactive terminal animation
and periodic noninteractive output. Persistent qualification
evidence remains independent of the terminal presentation.

Run the shared support regressions with:

~~~bash
python3 -B -m unittest discover \
    -s tools/development_support/tests -q
~~~
