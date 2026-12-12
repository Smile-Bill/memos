import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { diaryServiceClient } from "@/connect";
import { shouldRetry } from "@/lib/query-client";
import useCurrentUser from "./useCurrentUser";
import { discardDiaryMemoQueries, memoKeys } from "./useMemoQueries";

const statusKey = (user?: string) => ["diary-status", user] as const;

export function useDiaryStatus() {
  const user = useCurrentUser()?.name;
  const client = useQueryClient();
  return useQuery({
    queryKey: statusKey(user),
    queryFn: async ({ signal }) => {
      const status = await diaryServiceClient.getDiaryStatus({}, { signal });
      if (!status.unlocked) discardDiaryMemoQueries(client);
      return status;
    },
    enabled: Boolean(user),
    staleTime: 0,
    retry: shouldRetry,
  });
}

export function useDiaryMemos(
  filters: { month: string; date?: string; tag?: string; filter?: string; timeZone: string },
  unlocked: boolean,
) {
  const user = useCurrentUser()?.name;
  return useInfiniteQuery({
    queryKey: [...memoKeys.diaries(), user, filters] as const,
    initialPageParam: "",
    queryFn: ({ pageParam, signal }) => diaryServiceClient.listDiaryMemos({ ...filters, pageToken: pageParam }, { signal }),
    getNextPageParam: (page) => page.nextPageToken || undefined,
    placeholderData: (previous, query) => {
      const [, , previousUser, previousFilters] = query?.queryKey ?? [];
      // The sidebar's counts describe the whole month, independently of the selected day, tag or view.
      if (unlocked && previousUser === user && previousFilters?.month === filters.month && previousFilters.timeZone === filters.timeZone) {
        return previous;
      }
    },
    enabled: Boolean(user && unlocked),
    retry: shouldRetry,
  });
}

type DiaryAction =
  | { type: "unlock"; password: string }
  | { type: "set"; password: string; currentPassword: string }
  | { type: "reset"; password: string; accountPassword: string }
  | { type: "lock" | "disable" };

export function useDiaryAction() {
  const user = useCurrentUser()?.name;
  const client = useQueryClient();
  return useMutation({
    mutationFn: (action: DiaryAction) => {
      switch (action.type) {
        case "unlock":
          return diaryServiceClient.verifyDiaryPassword({ password: action.password });
        case "set":
          return diaryServiceClient.setDiaryPassword({ password: action.password, currentPassword: action.currentPassword });
        case "reset":
          return diaryServiceClient.resetDiaryPassword({ password: action.password, accountPassword: action.accountPassword });
        case "lock":
          return diaryServiceClient.lockDiary({});
        case "disable":
          return diaryServiceClient.disableDiary({});
      }
    },
    onSuccess: async (_response, action) => {
      if (action.type !== "unlock") discardDiaryMemoQueries(client);
      await client.invalidateQueries({ queryKey: statusKey(user) });
    },
    gcTime: 0,
  });
}
