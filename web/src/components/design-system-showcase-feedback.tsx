import * as m from "@compozy/i18n/messages/design_showcase";
import { useLocale } from "@compozy/i18n/react";
import {
  Accordion,
  AccordionContent,
  AccordionItem,
  AccordionTrigger,
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Empty,
  Kbd,
  Pill,
  Popover,
  PopoverContent,
  PopoverDescription,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
  Section,
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  toast,
} from "@compozy/ui";
import { BellIcon, GitBranchIcon, InfoIcon, Layers3Icon, PlayIcon } from "@compozy/ui/icons";

import { SectionLink } from "./design-system-showcase-section-link";
import { sectionById } from "./design-system-showcase-sections";

export function FeedbackSection() {
  const locale = useLocale();

  return (
    <Section
      id="feedback"
      data-testid="section-feedback"
      label={
        <SectionLink section={sectionById("feedback", locale)}>
          {m.design_showcase_feedback_alert_empty_toaster({}, { locale })}
        </SectionLink>
      }
      right={
        <Pill mono tone="warning">
          {m.design_showcase_state_badge({}, { locale })}
        </Pill>
      }
    >
      <div className="grid gap-3 pt-4 @2xl/showcase:grid-cols-2">
        <Alert>
          <InfoIcon />
          <AlertTitle>{m.design_showcase_scheduled_maintenance({}, { locale })}</AlertTitle>
          <AlertDescription>
            {m.design_showcase_runtime_will_reload_at_04_00_utc_to({}, { locale })}
          </AlertDescription>
        </Alert>
        <Alert variant="destructive">
          <InfoIcon />
          <AlertTitle>{m.design_showcase_connection_lost({}, { locale })}</AlertTitle>
          <AlertDescription>
            {m.design_showcase_reconnecting_to_compozyos_check_the_footer_indicator_for(
              {},
              { locale }
            )}
          </AlertDescription>
        </Alert>
      </div>
      <div className="pt-4">
        <Empty
          icon={Layers3Icon}
          title={m.design_showcase_ready_for_your_first_session({}, { locale })}
          description={m.design_showcase_pick_an_agent_above_or_hit_k_to({}, { locale })}
          action={
            <div className="flex flex-wrap justify-center items-center gap-2">
              <Button
                size="sm"
                onClick={() =>
                  toast.message(m.design_showcase_toast_fired({}, { locale }), {
                    description: m.design_showcase_sonner_works_out_of_the_box({}, { locale }),
                  })
                }
              >
                {m.design_showcase_fire_toast({}, { locale })}
              </Button>
              <Button size="sm" variant="outline">
                {m.design_showcase_read_the_docs({}, { locale })}
              </Button>
            </div>
          }
        />
      </div>
    </Section>
  );
}

export function OverlaysSection() {
  const locale = useLocale();

  return (
    <Section
      id="overlays"
      data-testid="section-overlays"
      label={
        <SectionLink section={sectionById("overlays", locale)}>
          {m.design_showcase_dialog_sheet_popover_tooltip({}, { locale })}
        </SectionLink>
      }
      right={
        <Pill mono tone="neutral">
          {m.design_showcase_motion_lower({}, { locale })}
        </Pill>
      }
    >
      <div className="flex flex-wrap items-center gap-3 pt-4">
        <Dialog>
          <DialogTrigger
            render={<Button variant="outline" data-testid="showcase-dialog-trigger" />}
          >
            {m.design_showcase_open_dialog({}, { locale })}
          </DialogTrigger>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>{m.design_showcase_delete_session({}, { locale })}</DialogTitle>
              <DialogDescription>
                {m.design_showcase_deleting_removes_the_replay_events_this_cannot_be(
                  {},
                  { locale }
                )}
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <DialogClose render={<Button variant="outline" />}>
                {m.design_showcase_cancel({}, { locale })}
              </DialogClose>
              <Button variant="destructive">{m.design_showcase_delete({}, { locale })}</Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        <Sheet>
          <SheetTrigger render={<Button variant="outline" data-testid="showcase-sheet-trigger" />}>
            {m.design_showcase_open_sheet({}, { locale })}
          </SheetTrigger>
          <SheetContent>
            <SheetHeader>
              <SheetTitle>{m.design_showcase_session_settings({}, { locale })}</SheetTitle>
              <SheetDescription>
                {m.design_showcase_configure_per_session_defaults_without_leaving_the_page(
                  {},
                  { locale }
                )}
              </SheetDescription>
            </SheetHeader>
            <SheetFooter>
              <SheetClose render={<Button variant="outline" />}>
                {m.design_showcase_close({}, { locale })}
              </SheetClose>
              <Button>{m.design_showcase_save_changes({}, { locale })}</Button>
            </SheetFooter>
          </SheetContent>
        </Sheet>

        <Popover>
          <PopoverTrigger
            render={<Button variant="outline" data-testid="showcase-popover-trigger" />}
          >
            {m.design_showcase_open_popover({}, { locale })}
          </PopoverTrigger>
          <PopoverContent>
            <PopoverHeader>
              <PopoverTitle>{m.design_showcase_quick_tip({}, { locale })}</PopoverTitle>
              <PopoverDescription>
                {m.design_showcase_press({}, { locale })}
                <Kbd>⌘</Kbd> + <Kbd>K</Kbd>
                {m.design_showcase_to_open_the_command_palette({}, { locale })}
              </PopoverDescription>
            </PopoverHeader>
          </PopoverContent>
        </Popover>

        <Tooltip>
          <TooltipTrigger
            render={
              <Button variant="outline" data-testid="showcase-tooltip-trigger">
                {m.design_showcase_hover_me({}, { locale })}
              </Button>
            }
          />
          <TooltipContent>{m.design_showcase_tooltip_body_copy({}, { locale })}</TooltipContent>
        </Tooltip>

        <DropdownMenu>
          <DropdownMenuTrigger
            render={<Button variant="outline" data-testid="showcase-menu-trigger" />}
          >
            {m.design_showcase_dropdown({}, { locale })}
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <DropdownMenuItem>
              <PlayIcon />
              {m.design_showcase_start_run({}, { locale })}
            </DropdownMenuItem>
            <DropdownMenuItem>
              <GitBranchIcon />
              {m.design_showcase_fork_session({}, { locale })}
            </DropdownMenuItem>
            <DropdownMenuItem>
              <BellIcon />
              {m.design_showcase_notify_on_completion({}, { locale })}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive">
              {m.design_showcase_delete({}, { locale })}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <div className="flex flex-col gap-4 pt-6">
        <Tabs defaultValue="overview">
          <TabsList>
            <TabsTrigger value="overview">{m.design_showcase_overview({}, { locale })}</TabsTrigger>
            <TabsTrigger value="events">{m.design_showcase_events({}, { locale })}</TabsTrigger>
            <TabsTrigger value="artifacts">
              {m.design_showcase_artifacts({}, { locale })}
            </TabsTrigger>
          </TabsList>
          <TabsContent value="overview">
            <p className="text-small-body text-muted-foreground">
              {m.design_showcase_tabs_host_section_switches_base_ui_driven_motion({}, { locale })}
            </p>
          </TabsContent>
          <TabsContent value="events">
            <p className="text-small-body text-muted-foreground">
              {m.design_showcase_replayable_event_timeline_lives_under_this_tab_in({}, { locale })}
            </p>
          </TabsContent>
          <TabsContent value="artifacts">
            <p className="text-small-body text-muted-foreground">
              {m.design_showcase_generated_files_with_their_provenance_chain({}, { locale })}
            </p>
          </TabsContent>
        </Tabs>
        <Accordion defaultValue={["item-1"]}>
          <AccordionItem value="item-1">
            <AccordionTrigger>
              {m.design_showcase_can_i_rewind_a_session({}, { locale })}
            </AccordionTrigger>
            <AccordionContent>
              {m.design_showcase_yes_every_session_is_fully_replayable_from_its({}, { locale })}
            </AccordionContent>
          </AccordionItem>
          <AccordionItem value="item-2">
            <AccordionTrigger>
              {m.design_showcase_does_it_work_offline({}, { locale })}
            </AccordionTrigger>
            <AccordionContent>
              {m.design_showcase_the_runtime_manages_agents_and_tasks_locally({}, { locale })}
            </AccordionContent>
          </AccordionItem>
        </Accordion>
        <Collapsible>
          <CollapsibleTrigger
            render={<Button variant="ghost" data-testid="showcase-collapsible-trigger" />}
          >
            {m.design_showcase_toggle_diagnostics({}, { locale })}
          </CollapsibleTrigger>
          <CollapsibleContent>
            <p className="text-small-body text-muted-foreground">
              {m.design_showcase_collapsed_content_reveals_with_a_css_animation({}, { locale })}
            </p>
          </CollapsibleContent>
        </Collapsible>
      </div>
    </Section>
  );
}
