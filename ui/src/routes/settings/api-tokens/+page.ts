import { graphql, query } from "#lib/graphql/client.js";
import type { PageLoad } from "./$types";

export const APITokens = graphql(`
  query APITokens {
    apiTokens {
      id
      name
      scope
      createdAt
      expiresAt
      lastUsedAt
    }
  }
`);

export const load: PageLoad = async ({ fetch }) => query(APITokens, {}, fetch);
