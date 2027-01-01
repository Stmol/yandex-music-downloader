# Release Process

Releases are tag-driven and must pass the release workflow before publication.

On pull requests, the [Release workflow](../.github/workflows/release.yml)
validates the code using the nearest reachable tag from
`git describe --tags --abbrev=0`. It skips publication. You can also run the
workflow manually from the default branch and enter the version to validate.
A push of a `v*` tag runs the same validation and publishes only
after it passes.

## Preflight

1. Update `CHANGELOG.md` with a section matching the exact `vX.Y.Z` tag.
2. Run `bash scripts/verify.sh`.
3. Set `VERSION` to the intended tag. Run `bash scripts/build.sh "$VERSION"`
   to recreate `build/` with six ZIP archives and `SHA256SUMS`.
4. Run `bash scripts/release-validate.sh "$VERSION"` to check the tag format,
   changelog heading, archive names and contents, and checksums.
5. On Linux amd64, extract the Linux amd64 archive and compare the output
   of `./yamdl --version` with `$VERSION`. Check `./yamdl --help` and
   `./yamdl download --help`. The workflow runs this smoke test separately
   from the archive validator.

## Version contract

The release tag is the source of the release version. Build metadata injects it
into the binary, and every archive name and checksum entry must contain the
same version. Development builds may use a Git-derived fallback, but a release
must fail closed when the tag and injected version disagree.

## Publication

Only the final publish job receives `contents: write`. Verification, security,
cross-build, archive, and checksum jobs must complete successfully first.
The workflow publishes the validated ZIP archives and `SHA256SUMS`. It uses
the matching section of `CHANGELOG.md` for the release notes. Preview them
with `bash scripts/extract-release-notes.sh "$VERSION" CHANGELOG.md` before
pushing the tag.
