import { configure } from "@testing-library/react";

// How long a test waits for something to appear. A busy machine needs more than the
// usual second, and a quick one never waits this long.
configure({ asyncUtilTimeout: 10_000 });
