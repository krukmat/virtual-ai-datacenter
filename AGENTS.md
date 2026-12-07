# Repository Guidelines

## Project Structure

This workspace starts with this guide. When adding the first module, use the chosen language’s directory conventions and document the locations of source code, tests, and any assets in the root `README.md`. Group code by responsibility and keep test fixtures close to the tests that use them. Name modules and functions for what they do, such as `capacity_planner` or `allocate_hosts`. Keep task IDs and planning labels in issue trackers and commit descriptions.

## Build, Test, and Development

When introducing a toolchain, add copyable commands to the `README.md` for installing dependencies, running locally, building, and running tests. State the working directory, runtime version, and any local services or environment variables those commands require. Once Git is initialized, run `git diff --check` to catch whitespace errors in unstaged changes and `git diff --cached --check` for staged changes.

## Coding and Testing

Follow the surrounding code’s indentation and naming conventions. Use the project’s formatter and linter once configured. Use the test framework’s discovery conventions and name tests for the behavior they check. When changing behavior, cover the affected path and any boundary or failure case that could regress. Run the relevant tests before requesting review and report which commands passed. Document any coverage threshold alongside the test command once one is configured.

## Commits and Pull Requests

Work and publish directly on `main` by default. Create a branch only when the operator explicitly requests one.

Use a short, imperative commit subject, such as `Document local setup`. Keep each change focused. In the pull request, summarize the behavior change, link the relevant issue when one exists, and list the verification you ran. Include screenshots for visible interface changes and call out any setup steps reviewers need to reproduce the result.
