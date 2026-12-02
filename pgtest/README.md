# pgtest

Gives a database test a schema of its own: `Schema(t)` creates a randomly
named schema in the database at `FEEDBACK_TEST_DATABASE_URL`, drops it when
the test ends, and skips the test when the variable is unset.
