import { timestampDate } from "@bufbuild/protobuf/wkt";
import { ConnectError } from "@connectrpc/connect";
import { Button, buttonClasses, Spinner } from "@usememos/ui";
import dayjs from "dayjs";
import { LockIcon } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { DiaryPasswordDialog } from "@/components/Diary/DiaryPasswordDialog";
import { MemoEditor } from "@/components/MemoEditor";
import MemoView from "@/components/MemoView";
import { isDiaryLockedError } from "@/connect";
import { useAppSidebar } from "@/contexts/AppSidebarContext";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useDiaryAction, useDiaryMemos, useDiaryStatus } from "@/hooks/useDiaryQueries";
import { useMemoViews } from "@/hooks/useUserQueries";
import i18n from "@/i18n";
import { formatDayLabel, getCurrentMonth, parseLocalDate } from "@/lib/calendar-utils";
import { getMemoViewId } from "@/lib/memo-views";
import { showErrorToast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { ROUTES } from "@/router/routes";
import { useTranslate } from "@/utils/i18n";

const DIARY_IDLE_MS = 30 * 60 * 1000;

export default function Diary() {
  const t = useTranslate();
  const user = useCurrentUser();
  const { setDiary } = useAppSidebar();
  const status = useDiaryStatus();
  const { mutateAsync, isPending: isLocking } = useDiaryAction();
  const [unlockDialog, setUnlockDialog] = useState(true);
  const [month, setMonth] = useState(getCurrentMonth);
  const [date, setDate] = useState<string>();
  const [tag, setTag] = useState<string>();
  const [viewId, setViewId] = useState<string>();
  const [timeZone] = useState(() => Intl.DateTimeFormat().resolvedOptions().timeZone);
  const unlocked = Boolean(status.data?.unlocked && status.isFetchedAfterMount && !status.isError);
  const { data: views } = useMemoViews(unlocked ? user?.name : undefined);
  const filter = views?.find((view) => getMemoViewId(view.name) === viewId)?.filter;
  const timeline = useDiaryMemos({ month, date, tag, filter, timeZone }, unlocked);
  const lockedByServer = isDiaryLockedError(timeline.error);
  const { refetch: refetchStatus } = status;

  useEffect(() => {
    if (!unlocked) return;
    if (lockedByServer) {
      setUnlockDialog(true);
      void refetchStatus();
      return;
    }
    if (timeline.dataUpdatedAt === 0) return;
    const timer = window.setTimeout(
      () => {
        setUnlockDialog(true);
        void refetchStatus();
      },
      Math.max(0, timeline.dataUpdatedAt + DIARY_IDLE_MS - Date.now()),
    );
    return () => window.clearTimeout(timer);
  }, [lockedByServer, refetchStatus, timeline.dataUpdatedAt, unlocked]);

  const lock = async () => {
    try {
      await mutateAsync({ type: "lock" });
      setUnlockDialog(true);
    } catch (error) {
      showErrorToast(ConnectError.from(error).rawMessage);
    }
  };

  const changeMonth = useCallback((next: string) => {
    setMonth(next);
    setDate(undefined);
    setTag(undefined);
  }, []);
  const toggleDate = useCallback((next: string) => setDate((selected) => (selected === next ? undefined : next)), []);
  const { dateCounts, tagCounts } = timeline.data?.pages[0] ?? {};

  useEffect(() => {
    setDiary(
      unlocked && !lockedByServer
        ? {
            month,
            date,
            tag,
            viewId,
            dateCounts,
            tagCounts,
            onMonthChange: changeMonth,
            onDayClick: toggleDate,
            onTagChange: setTag,
            onViewChange: setViewId,
          }
        : undefined,
    );
  }, [changeMonth, date, dateCounts, lockedByServer, month, setDiary, tag, tagCounts, toggleDate, unlocked, viewId]);
  useEffect(() => () => setDiary(undefined), [setDiary]);

  const memos = timeline.data?.pages.flatMap((items) => items.memos) ?? [];

  return (
    <section className="mx-auto flex w-full max-w-2xl flex-col gap-5">
      <header className="flex items-center justify-between gap-2">
        <h1 className="mu-heading text-mu-text">{t("setting.diary.label")}</h1>
        {unlocked && !lockedByServer && (
          <Button variant="neutral" icon={<LockIcon />} onClick={lock} loading={isLocking}>
            {t("diary.lock")}
          </Button>
        )}
      </header>
      {status.isError ? (
        <p role="alert" className="mu-body text-mu-text-secondary">
          {ConnectError.from(status.error).rawMessage}
        </p>
      ) : !status.isFetchedAfterMount ? (
        <Spinner />
      ) : !status.data?.enabled ? (
        <Link to={`${ROUTES.SETTING}#diary`} className={cn(buttonClasses({ variant: "neutral" }), "self-start")}>
          {t("diary.enable")}
        </Link>
      ) : !unlocked || lockedByServer ? (
        <>
          <Button variant="neutral" className="self-start" onClick={() => setUnlockDialog(true)}>
            {t("diary.unlock")}
          </Button>
          {unlockDialog && <DiaryPasswordDialog mode="unlock" onClose={() => setUnlockDialog(false)} />}
        </>
      ) : (
        <div className="flex min-w-0 flex-col gap-3">
          <MemoEditor
            draft={{ scope: "diary", diary: true, createTime: date ? parseLocalDate(date) : undefined }}
            placeholder={t("editor.any-thoughts")}
          />
          {timeline.isError ? (
            <p role="alert" className="mu-body text-mu-text-secondary">
              {ConnectError.from(timeline.error).rawMessage}
            </p>
          ) : timeline.isPending || timeline.isPlaceholderData ? (
            <Spinner />
          ) : (
            <>
              {memos.length === 0 && <p className="mu-body text-mu-text-secondary">{t("diary.empty")}</p>}
              {memos.map((memo, index) => {
                const created = memo.createTime && dayjs(timestampDate(memo.createTime)).format("YYYY-MM-DD");
                const previous = memos[index - 1]?.createTime;
                return (
                  <div key={memo.name} className="flex flex-col gap-2">
                    {created && (!previous || dayjs(timestampDate(previous)).format("YYYY-MM-DD") !== created) && (
                      <h2 className="mu-label text-mu-text-secondary">{formatDayLabel(created, i18n.language)}</h2>
                    )}
                    <MemoView memo={memo} parentPage={ROUTES.DIARY} timeDisplay="time" />
                  </div>
                );
              })}
              {timeline.hasNextPage && (
                <Button
                  variant="neutral"
                  className="self-center"
                  loading={timeline.isFetchingNextPage}
                  onClick={() => timeline.fetchNextPage()}
                >
                  {t("common.more")}
                </Button>
              )}
            </>
          )}
        </div>
      )}
    </section>
  );
}
