import { equals } from "@bufbuild/protobuf";
import { useCallback, useEffect, useRef } from "react";
import { AttachmentSchema } from "@/types/proto/api/attachment_service_pb";
import { LocationSchema } from "@/types/proto/api/memo_service_pb";
import { cacheService, type EditorDraft } from "../services";
import { type EditorState, useEditorStore } from "../state";

const draftFromState = ({ content, metadata }: EditorState): EditorDraft => ({
  content,
  attachments: metadata.attachments,
  location: metadata.location ?? null,
  space: metadata.space,
  visibility: metadata.visibility,
});

const sameDraft = (left: EditorDraft, right: EditorDraft): boolean =>
  left.content === right.content &&
  left.space === right.space &&
  left.visibility === right.visibility &&
  (left.location === right.location || (!!left.location && !!right.location && equals(LocationSchema, left.location, right.location))) &&
  left.attachments.length === right.attachments.length &&
  left.attachments.every((attachment, index) => {
    const other = right.attachments[index];
    return other !== undefined && equals(AttachmentSchema, attachment, other);
  });

/**
 * Persists the editor's content and already-uploaded attachments to localStorage
 * as a draft. Subscribes to the editor store directly rather than taking draft
 * state as props, so the component that mounts this hook does not re-render on
 * every keystroke.
 */
export const useAutoSave = (key: string, enabled = true) => {
  const store = useEditorStore();
  const latestDraftRef = useRef<EditorDraft | undefined>(undefined);
  const discardedDraftRef = useRef<EditorDraft | undefined>(undefined);

  useEffect(() => {
    if (!enabled) return;

    const persist = (draft: EditorDraft) => {
      latestDraftRef.current = draft;
      if (discardedDraftRef.current !== undefined && !sameDraft(discardedDraftRef.current, draft)) {
        discardedDraftRef.current = undefined;
      }
      cacheService.save(key, draft);
    };

    const syncDraft = () => {
      const state = store.getState();
      if (state.metadata.diary) {
        if (latestDraftRef.current) cacheService.clear(key);
        latestDraftRef.current = undefined;
        return;
      }
      const draft = draftFromState(state);
      if (!latestDraftRef.current || !sameDraft(draft, latestDraftRef.current)) persist(draft);
    };
    syncDraft();
    return store.subscribe(syncDraft);
  }, [store, key, enabled]);

  useEffect(() => {
    if (!enabled) return;

    const flushDraft = () => {
      const draft = latestDraftRef.current;
      if (!draft || store.getState().metadata.diary || (discardedDraftRef.current && sameDraft(discardedDraftRef.current, draft))) {
        return;
      }
      cacheService.saveNow(key, draft);
    };
    const handleVisibilityChange = () => {
      if (document.visibilityState === "hidden") {
        flushDraft();
      }
    };

    window.addEventListener("pagehide", flushDraft);
    document.addEventListener("visibilitychange", handleVisibilityChange);

    return () => {
      // Flush on unmount (e.g. editor closes) to ensure the draft is persisted
      // before the component is torn down — distinct from the visibility flush above.
      flushDraft();
      window.removeEventListener("pagehide", flushDraft);
      document.removeEventListener("visibilitychange", handleVisibilityChange);
    };
  }, [store, key, enabled]);

  const discardDraft = useCallback(() => {
    discardedDraftRef.current = latestDraftRef.current;
    cacheService.clear(key);
  }, [key]);

  return { discardDraft };
};
