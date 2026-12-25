import type React from "react";
import { useId, useRef, useState } from "react";

import { isImeKey } from "../../../lib/ime-key";
import { hasKeyModifier } from "../../../lib/key-modifier";
import { foldSearchText, searchTextIncludes } from "../../../lib/search-text";
import type { FilterFieldConfig } from "../filter-types";
import { scheduleFilterDomSync, scrollFilterOptionIntoView } from "./use-filter-context";

interface UseFilterSubmenuContentOptions<T = unknown> {
  field: FilterFieldConfig<T>;
  currentValues: T[];
  isMultiSelect: boolean;
  isActive?: boolean;
  onBack?: () => void;
  onClose?: () => void;
  onToggle: (value: T, isSelected: boolean) => void;
}

export function useFilterSubmenuContent<T = unknown>({
  field,
  currentValues,
  isMultiSelect,
  isActive,
  onBack,
  onClose,
  onToggle,
}: UseFilterSubmenuContentOptions<T>) {
  const [searchInput, setSearchInput] = useState("");
  const [highlightedIndex, setHighlightedIndex] = useState(-1);
  const inputRef = useRef<HTMLInputElement>(null);
  const baseId = useId();

  const focusSubmenuSearchInput = (node: HTMLInputElement | null) => {
    inputRef.current = node;
    if (node && isActive && field.searchable !== false) {
      scheduleFilterDomSync(() => node.focus());
    }
  };

  const focusSubmenuListbox = (node: HTMLDivElement | null) => {
    if (node && isActive && field.searchable === false) {
      scheduleFilterDomSync(() => node.focus());
    }
  };

  const focusSearchInput = () => {
    inputRef.current?.focus();
  };

  /** The keyboard moves the highlight, so the option can be out of view. */
  const moveHighlight = (index: number) => {
    setHighlightedIndex(index);
    if (isActive) {
      scrollFilterOptionIntoView(baseId, index);
    }
  };

  const currentValueSet = new Set(currentValues);
  const search = foldSearchText(searchInput);
  const filteredOptions =
    field.options?.filter(
      option => currentValueSet.has(option.value) || searchTextIncludes(option.label, search)
    ) ?? [];

  const activeHighlightedIndex =
    highlightedIndex >= 0 ? highlightedIndex : isActive && filteredOptions.length > 0 ? 0 : -1;

  const handleSearchInputChange = (event: React.ChangeEvent<HTMLInputElement>) => {
    setSearchInput(event.target.value);
    setHighlightedIndex(-1);
  };

  const selectHighlightedOption = () => {
    const option = filteredOptions[activeHighlightedIndex];
    if (!option) return;

    onToggle(option.value as T, currentValues.includes(option.value));
    if (!isMultiSelect) {
      onBack?.();
    }
  };

  const handleNavigationKeyDown = (event: React.KeyboardEvent<HTMLElement>) => {
    event.stopPropagation();
    if (isImeKey(event)) return;
    // A modified key edits the text or is a chord. It never moves the highlight.
    if (hasKeyModifier(event)) return;
    if (event.key === "ArrowDown") {
      event.preventDefault();
      if (filteredOptions.length > 0) {
        moveHighlight(
          activeHighlightedIndex < filteredOptions.length - 1 ? activeHighlightedIndex + 1 : 0
        );
      }
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      if (filteredOptions.length > 0) {
        moveHighlight(
          activeHighlightedIndex > 0 ? activeHighlightedIndex - 1 : filteredOptions.length - 1
        );
      }
    } else if (event.key === "ArrowLeft") {
      event.preventDefault();
      onBack?.();
    } else if (event.key === "Enter" && activeHighlightedIndex >= 0) {
      event.preventDefault();
      selectHighlightedOption();
    } else if (event.key === "Escape") {
      event.preventDefault();
      onClose?.();
    }
  };

  const handleListboxKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (field.searchable === false) {
      handleNavigationKeyDown(event);
    }
  };

  return {
    activeHighlightedIndex,
    baseId,
    filteredOptions,
    focusSearchInput,
    focusSubmenuListbox,
    focusSubmenuSearchInput,
    handleListboxKeyDown,
    handleSearchInputChange,
    handleSearchInputKeyDown: handleNavigationKeyDown,
    /** The pointer highlights the option under it, so the list stays still. */
    highlightSubmenuOption: setHighlightedIndex,
    searchInput,
  };
}
