import { serverAuthTokenAtom } from "@/app/(main)/_atoms/server-status.atoms"
import { SubTranslate_AiringEntry, SubTranslate_GlossaryEntry, SubTranslate_Job, SubTranslate_Settings } from "@/api/generated/types"
import { useGetAnimeCollection } from "@/api/hooks/anilist.hooks"
import {
    downloadSubtitleTranslationFile,
    useCancelSubtitleTranslationAiring,
    useCancelSubtitleTranslationJob,
    useCheckSubtitleTranslationAiring,
    useDeleteSubtitleTranslationJob,
    useGetSubtitleTranslationGlossary,
    useGetSubtitleTranslationInfo,
    useGetSubtitleTranslationSettings,
    useListSubtitleTranslationAiring,
    useListSubtitleTranslationJobs,
    useRetrySubtitleTranslationJob,
    useSaveSubtitleTranslationGlossary,
    useSaveSubtitleTranslationSettings,
    useTestSubtitleTranslationServer,
} from "@/api/hooks/subtranslate.hooks"
import { useWebsocketMessageListener } from "@/app/(main)/_hooks/handle-websockets"
import { SecretSettingField } from "@/app/(main)/settings/_components/secret-setting-field"
import { SettingsCard } from "@/app/(main)/settings/_components/settings-card"
import { SettingsIsDirty, SettingsSubmitButton } from "@/app/(main)/settings/_components/settings-submit-button"
import { ConfirmationDialog, useConfirmationDialog } from "@/components/shared/confirmation-dialog"
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from "@/components/ui/accordion"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { DropdownMenu, DropdownMenuItem } from "@/components/ui/dropdown-menu"
import { defineSchema, Field, Form } from "@/components/ui/form"
import { LoadingSpinner } from "@/components/ui/loading-spinner"
import { NumberInput } from "@/components/ui/number-input"
import { ProgressBar } from "@/components/ui/progress-bar"
import { Select } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { TextInput } from "@/components/ui/text-input"
import { WSEvents } from "@/lib/server/ws-events"
import {
    airingIsOpen,
    airingStatusLabel,
    buildSettingsPatch,
    cleanGlossary,
    DEFAULT_SUBTRANSLATE_URL,
    formatMB,
    formatUnix,
    fromEnvNote,
    GLOSSARY_KINDS,
    isFromEnv,
    jobIsActive,
    jobStatusIntent,
    jobStatusLabel,
    newGlossaryEntry,
    presetLabel,
    settingsToFormValues,
    SUBTRANSLATE_JOB_STATUSES,
    SUBTRANSLATE_PRESETS,
    SUBTRANSLATE_TARGETS,
    SubTranslateFormValues,
    targetLabel,
    validateFormValues,
} from "@/lib/subtranslate/subtranslate"
import { useQueryClient } from "@tanstack/react-query"
import { useAtomValue } from "jotai"
import React from "react"
import { UseFormReturn } from "react-hook-form"
import { toast } from "sonner"
import { API_ENDPOINTS } from "@/api/generated/endpoints"

/**
 * Garceslab Anime: Settings → Translation. Spanish subtitles made on your server by a local
 * language model when a file has none (docs/features/subtitle-translation-implementation.md,
 * plan Adenda 3 A3.10). The API key is never shown: only whether one is saved.
 */
export function SubtitleTranslationSettings() {
    const { data: settings, isLoading } = useGetSubtitleTranslationSettings()
    const titles = useAnimeTitles()
    const qc = useQueryClient()

    // The status event reaches only the devices that wait for a job; when it does, refresh the list.
    useWebsocketMessageListener({
        type: WSEvents.SUBTITLE_TRANSLATION,
        onMessage: () => {
            void qc.invalidateQueries({ queryKey: [API_ENDPOINTS.SUBTRANSLATE.ListSubtitleTranslationJobs.key] })
        },
    })

    if (isLoading) return <LoadingSpinner />
    if (!settings) return <p className="text-sm text-[--muted]">The translation settings couldn't be loaded.</p>

    return (
        <div data-subtitle-translation-settings className="space-y-4">
            <LiveStatusCard />
            <SettingsFormCard settings={settings} />
            <JobsCard titles={titles} />
            <AiringCard titles={titles} />
            <GlossaryCard titles={titles} />
        </div>
    )
}

/** AniList id → title, from the profile's anime list (empty while it loads). */
function useAnimeTitles(): Map<number, string> {
    const { data } = useGetAnimeCollection()
    return React.useMemo(() => {
        const m = new Map<number, string>()
        for (const list of data?.MediaListCollection?.lists ?? []) {
            for (const e of list.entries ?? []) {
                const media = e.media
                if (!media) continue
                const t = media.title?.userPreferred || media.title?.romaji || media.title?.english
                if (t) m.set(media.id, t)
            }
        }
        return m
    }, [data])
}

function animeName(titles: Map<number, string>, id: number): string {
    if (id === 0) return "All anime"
    return titles.get(id) ?? `Anime #${id}`
}

// ---------------------------------------------------------------------------------------------
// Live status
// ---------------------------------------------------------------------------------------------

function LiveStatusCard() {
    const { data: info } = useGetSubtitleTranslationInfo(true)
    if (!info) return null
    return (
        <SettingsCard title="Status">
            <div className="space-y-2 text-sm" data-subtitle-translation-status={info.online ? "online" : "offline"}>
                <div className="flex flex-wrap gap-2 items-center">
                    {!info.enabled
                        ? <Badge intent="gray">Turned off</Badge>
                        : <Badge intent={info.online ? "success" : "alert"}>{info.online ? "Online" : "Offline"}</Badge>}
                    {(info.models ?? []).map(m => <Badge key={m} intent="gray" size="sm">{m}</Badge>)}
                </div>
                {info.enabled && !info.online && info.lastError && (
                    <p className="text-[--muted]">The translation server isn't answering: {info.lastError}</p>
                )}
                <div className="grid grid-cols-2 md:grid-cols-3 gap-2 text-[--muted]">
                    <span>Translating now: <b className="text-[--foreground]">{info.running}</b></span>
                    <span>Waiting: <b className="text-[--foreground]">{info.queued}</b></span>
                    <span>Finishing after viewers left: <b className="text-[--foreground]">{info.finishing}</b></span>
                    <span>Next episodes being prepared: <b className="text-[--foreground]">{info.prefetches}</b></span>
                    <span>Saved translations: <b className="text-[--foreground]">{info.stored}</b> ({formatMB(info.storedMb)})</span>
                    {!!info.checkedAt && <span>Last checked: {new Date(info.checkedAt * 1000).toLocaleTimeString()}</span>}
                    <span>CPU: <b className="text-[--foreground]">{info.cpuTempC ? `${Math.round(info.cpuTempC)} °C` : "unknown"}</b></span>
                    <span>GPU: <b className="text-[--foreground]">{info.gpuTempC ? `${Math.round(info.gpuTempC)} °C` : "unknown"}</b></span>
                    {info.thermalPaused && <span><Badge intent="warning" size="sm">Paused: the machine is hot</Badge></span>}
                </div>
            </div>
        </SettingsCard>
    )
}

// ---------------------------------------------------------------------------------------------
// Settings
// ---------------------------------------------------------------------------------------------

const settingsSchema = defineSchema(({ z }) => z.object({
    enabled: z.boolean(),
    url: z.string(),
    apiKey: z.string().optional().default(""),
    clearApiKey: z.boolean().optional().default(false),
    modelEquilibrado: z.string(),
    modelCalidad: z.string(),
    defaultPreset: z.string(),
    defaultTarget: z.string(),
    honorifics: z.string(),
    signs: z.string(),
    gapFallback: z.string(),
    maxWaitSec: z.number().min(5).max(10),
    sourceLanguages: z.string(),
    prepareNext: z.boolean(),
    airingQueue: z.boolean(),
    autoSync: z.boolean(),
    keepForever: z.boolean(),
    retentionDays: z.number().min(0),
    maxSizeMb: z.number().min(0),
    maxLiveJobs: z.number().min(0),
    slots: z.number().min(0),
    contextTokens: z.number().min(0),
    thermalCpuPause: z.number().min(0),
    thermalGpuPause: z.number().min(0),
    thermalCpuResume: z.number().min(0),
    thermalGpuResume: z.number().min(0),
    batchPauseSec: z.number().min(0),
    allowScan: z.boolean(),
    nightFrom: z.number().min(0).max(23),
    nightTo: z.number().min(0).max(23),
}))

function SettingsFormCard({ settings }: { settings: SubTranslate_Settings }) {
    const { mutate: save, isPending } = useSaveSubtitleTranslationSettings()
    const { data: info } = useGetSubtitleTranslationInfo(true)
    const formRef = React.useRef<UseFormReturn<any>>(null)
    const env = (k: string) => isFromEnv(settings, k)
    const envHelp = (k: string, help?: string) => (env(k) ? fromEnvNote(k) : help)

    return (
        <Form
            key={JSON.stringify(settings)}
            schema={settingsSchema}
            mRef={formRef}
            defaultValues={settingsToFormValues(settings)}
            onSubmit={data => {
                const values = data as SubTranslateFormValues
                const err = validateFormValues(values)
                if (err) {
                    toast.error(err)
                    return
                }
                const patch = buildSettingsPatch(settings, values)
                if (Object.keys(patch).length === 0) {
                    toast.info("Nothing to save")
                    return
                }
                save(patch, {
                    onSuccess: () => formRef.current?.reset({ ...formRef.current.getValues(), apiKey: "", clearApiKey: false }),
                })
            }}
            stackClass="space-y-4"
        >
            {f => (
                <>
                    <SettingsIsDirty />
                    <SettingsCard title="Connection">
                        <Field.Switch
                            side="right"
                            name="enabled"
                            label="Enable subtitle translation"
                            help={envHelp("enabled", "When an episode has no Spanish subtitles, translate them on your server.")}
                            disabled={env("enabled")}
                        />
                        <Field.Text
                            name="url"
                            label="Server URL"
                            placeholder={DEFAULT_SUBTRANSLATE_URL}
                            help={envHelp("url", "Any OpenAI-compatible server on your network. Nothing leaves your server.")}
                            disabled={env("url")}
                        />
                        {env("apiKey") ? (
                            <p className="text-sm text-[--muted]">API key: {fromEnvNote("apiKey")}</p>
                        ) : (
                            <SecretSettingField
                                name="apiKey"
                                clearName="clearApiKey"
                                configured={settings.apiKeyConfigured}
                                label="API key"
                                placeholder="Optional"
                                help="Only if your translation server asks for one. It stays on the server and is never shown again. Changing the server URL removes it unless you type it again."
                            />
                        )}
                        <ModelFields models={info?.models ?? []} />
                        <Field.Select
                            name="defaultPreset"
                            label="Default quality"
                            options={SUBTRANSLATE_PRESETS.map(p => ({ value: p.value, label: p.label }))}
                            help="High quality is slower and needs its own model."
                        />
                        <TestConnection dirty={f.formState.isDirty} />
                    </SettingsCard>

                    <SettingsCard title="Translation">
                        <Field.Select
                            name="defaultTarget"
                            label="Spanish variant"
                            options={SUBTRANSLATE_TARGETS.map(t => ({ value: t.value, label: t.label }))}
                        />
                        <Field.Select
                            name="honorifics"
                            label="Honorifics (-san, -kun, senpai…)"
                            options={[
                                { value: "keep", label: "Keep them" },
                                { value: "adapt", label: "Adapt them to Spanish" },
                            ]}
                        />
                        <Field.Select
                            name="signs"
                            label="On-screen signs and text"
                            options={[
                                { value: "none", label: "Don't translate" },
                                { value: "simple", label: "Only simple ones" },
                                { value: "all", label: "Translate all" },
                            ]}
                        />
                        <Field.Select
                            name="gapFallback"
                            label="Parts not translated yet"
                            help="What the translated track shows while a line isn't ready. For every profile; each profile only switches automatic translation on or off on the TV."
                            options={[
                                { value: "source", label: "The original line, faded" },
                                { value: "none", label: "Nothing" },
                            ]}
                        />
                        <Field.Text
                            name="sourceLanguages"
                            label="Translate from (in this order)"
                            placeholder="en, pt-BR, fr"
                            help="Language codes separated by commas. The first one the episode has is used."
                        />
                    </SettingsCard>

                    <SettingsCard title="Playback">
                        <Field.Number
                            name="maxWaitSec"
                            label="Longest wait before playing (seconds)"
                            min={5}
                            max={10}
                            help="How long the TV waits for the first translated lines. 5 to 10 seconds."
                        />
                        <Field.Switch
                            side="right"
                            name="prepareNext"
                            label="Prepare the next episode"
                            help="Translate the next episode while you watch, so it's ready when you get there."
                        />
                        <Field.Switch
                            side="right"
                            name="airingQueue"
                            label="Translate new episodes when they come out"
                            help="For anime you're watching that are still airing."
                        />
                        <Field.Switch
                            side="right"
                            name="autoSync"
                            label="Timing correction"
                            help="Fix Spanish subtitles that are out of sync with the video."
                        />
                    </SettingsCard>

                    <SettingsCard title="Storage">
                        <Field.Switch
                            side="right"
                            name="keepForever"
                            label="Keep translations forever"
                            disabled={env("retentionDays")}
                            help={envHelp("retentionDays")}
                        />
                        {!f.watch("keepForever") && (
                            <Field.Number
                                name="retentionDays"
                                label="Delete translations not watched for (days)"
                                min={90}
                                disabled={env("retentionDays")}
                                help={envHelp("retentionDays", "At least 90 days.")}
                            />
                        )}
                        <Field.Number
                            name="maxSizeMb"
                            label="Size limit (MB)"
                            min={0}
                            disabled={env("maxSizeMb")}
                            help={envHelp("maxSizeMb", "0 means no limit. When it's full, the oldest translations are deleted first.")}
                        />
                    </SettingsCard>

                    <Accordion
                        type="single"
                        collapsible
                        triggerClass="text-[--muted] dark:data-[state=open]:text-white px-0 dark:hover:bg-transparent hover:bg-transparent dark:hover:text-white hover:text-black"
                        contentClass="p-4 border rounded-[--radius-md] bg-[--paper] space-y-4"
                    >
                        <AccordionItem value="advanced">
                            <AccordionTrigger>
                                <h4>Advanced</h4>
                            </AccordionTrigger>
                            <AccordionContent className="space-y-4">
                                <Field.Number
                                    name="maxLiveJobs"
                                    label="Viewers translated at the same time"
                                    min={0}
                                    disabled={env("maxLiveJobs")}
                                    help={envHelp("maxLiveJobs", "0 uses the server's default.")}
                                />
                                <Field.Number
                                    name="slots"
                                    label="Model slots"
                                    min={0}
                                    help="How many requests the translation server runs at once. 0 uses the server's default."
                                />
                                <Field.Number
                                    name="contextTokens"
                                    label="Context per request (tokens)"
                                    min={0}
                                    help="The model's context for one request: llama-server's -c divided by -np. 8192 on a 4 GB GPU. Batches are split to fit. 0 uses the server's default."
                                />
                                <Field.Number
                                    name="thermalCpuPause"
                                    label="Pause when the CPU reaches (°C)"
                                    min={0}
                                    help="Translation pauses while the CPU's median temperature (3 readings, 5 s apart) is at or above this. 0 uses the default, 82."
                                />
                                <Field.Number
                                    name="thermalGpuPause"
                                    label="Pause when the GPU reaches (°C)"
                                    min={0}
                                    help="0 uses the default, 80."
                                />
                                <Field.Number
                                    name="thermalCpuResume"
                                    label="Resume when the CPU is at (°C)"
                                    min={0}
                                    help="Translation resumes once the CPU is at or below this and the GPU at or below its value. 0 uses the default, 70."
                                />
                                <Field.Number
                                    name="thermalGpuResume"
                                    label="Resume when the GPU is at (°C)"
                                    min={0}
                                    help="0 uses the default, 65."
                                />
                                <Field.Number
                                    name="batchPauseSec"
                                    label="Pause between batches (seconds)"
                                    min={0}
                                    help="A pause after each request to the model: a cooler GPU and quieter fans, at a cost in speed (4 s kept the GPU at 66–69 °C at about 56 % of the speed). 0: no pause."
                                />
                                <Field.Switch
                                    side="right"
                                    name="allowScan"
                                    label="Allow reading whole files"
                                    help="Some files have no subtitle index; reading the whole file is slower and uses more of your download quota."
                                />
                                <div className="flex flex-col md:flex-row gap-4">
                                    <Field.Number
                                        name="nightFrom"
                                        label="New episodes: start at (hour)"
                                        min={0}
                                        max={23}
                                    />
                                    <Field.Number
                                        name="nightTo"
                                        label="End at (hour)"
                                        min={0}
                                        max={23}
                                    />
                                </div>
                                <p className="text-xs text-[--muted]">
                                    New episodes are translated only between these hours. The same hour in both means any time.
                                </p>
                            </AccordionContent>
                        </AccordionItem>
                    </Accordion>

                    <SettingsSubmitButton isPending={isPending} />
                </>
            )}
        </Form>
    )
}

/** The model of each quality preset: one the server announces, or any name. */
function ModelFields({ models }: { models: string[] }) {
    const listId = "subtranslate-models"
    return (
        <div className="space-y-2">
            <div className="flex flex-col md:flex-row gap-4">
                <Field.Text
                    name="modelEquilibrado"
                    label="Model for Balanced"
                    placeholder="equilibrado"
                    list={listId}
                    autoComplete="off"
                />
                <Field.Text
                    name="modelCalidad"
                    label="Model for High quality (optional)"
                    placeholder="calidad"
                    list={listId}
                    autoComplete="off"
                />
            </div>
            <datalist id={listId}>
                {models.map(m => <option key={m} value={m} />)}
            </datalist>
            <p className="text-xs text-[--muted]">
                {models.length
                    ? `Models on the server: ${models.join(", ")}. Pick one or type its name; empty uses the preset's name.`
                    : "Type the model's name as your translation server knows it; empty uses the preset's name."}
            </p>
        </div>
    )
}

function TestConnection({ dirty }: { dirty: boolean }) {
    const { mutate: test, data: result, isPending, reset } = useTestSubtitleTranslationServer()
    return (
        <div className="space-y-2" data-subtitle-translation-test>
            <div className="flex flex-wrap items-center gap-2">
                <Button type="button" intent="gray-subtle" size="sm" loading={isPending} onClick={() => {
                    reset()
                    test()
                }}>
                    Test connection
                </Button>
                {dirty && <span className="text-xs text-[--muted]">The test uses the saved settings: save first.</span>}
            </div>
            {result && (
                <div className="p-3 rounded-[--radius-md] border text-sm space-y-1" data-subtitle-translation-test-result={result.ok ? "ok" : "error"}>
                    <Badge intent={result.ok ? "success" : "alert"}>{result.ok ? "It works" : "It doesn't work"}</Badge>
                    {result.error && <p className="text-[--muted]">{result.error}</p>}
                    {!!result.models?.length && <p>Models: {result.models.join(", ")}</p>}
                    {result.sample && <p>Sample: <i>{result.sample}</i></p>}
                    <p className="text-[--muted]">
                        Took {(result.millis / 1000).toFixed(1)} s
                        {result.tokensPerSecond > 0 && ` · ${result.tokensPerSecond.toFixed(1)} tokens per second`}
                    </p>
                </div>
            )}
        </div>
    )
}

// ---------------------------------------------------------------------------------------------
// Jobs
// ---------------------------------------------------------------------------------------------

function JobsCard({ titles }: { titles: Map<number, string> }) {
    const [status, setStatus] = React.useState("all")
    const { data: jobs, isLoading } = useListSubtitleTranslationJobs({ status: status === "all" ? undefined : status })

    return (
        <SettingsCard title="Translations">
            <div className="space-y-3" data-subtitle-translation-jobs>
                <div className="max-w-xs">
                    <Select
                        label="Show"
                        value={status}
                        onValueChange={setStatus}
                        options={[{ value: "all", label: "All" }, ...SUBTRANSLATE_JOB_STATUSES.map(s => ({ value: s.value, label: s.label }))]}
                    />
                </div>
                {isLoading ? <LoadingSpinner /> : !jobs?.length ? (
                    <p className="text-sm text-[--muted]">No translations yet.</p>
                ) : (
                    <div className="overflow-x-auto">
                        <Table>
                            <TableHeader>
                                <TableRow>
                                    <TableHead>Anime</TableHead>
                                    <TableHead>Episode</TableHead>
                                    <TableHead>From</TableHead>
                                    <TableHead>To</TableHead>
                                    <TableHead>Quality</TableHead>
                                    <TableHead>Status</TableHead>
                                    <TableHead>Progress</TableHead>
                                    <TableHead>Left untranslated</TableHead>
                                    <TableHead>Date</TableHead>
                                    <TableHead></TableHead>
                                </TableRow>
                            </TableHeader>
                            <TableBody>
                                {jobs.map(j => <JobRow key={j.id} job={j} titles={titles} />)}
                            </TableBody>
                        </Table>
                    </div>
                )}
            </div>
        </SettingsCard>
    )
}

function JobRow({ job, titles }: { job: SubTranslate_Job, titles: Map<number, string> }) {
    const password = useAtomValue(serverAuthTokenAtom)
    const { mutate: retry, isPending: retrying } = useRetrySubtitleTranslationJob(job.id)
    const { mutate: cancel, isPending: cancelling } = useCancelSubtitleTranslationJob(job.id)
    const { mutate: del, isPending: deleting } = useDeleteSubtitleTranslationJob(job.id)
    const [downloading, setDownloading] = React.useState(false)
    const confirmDelete = useConfirmationDialog({
        title: "Delete this translation?",
        description: "The translated subtitles are deleted. They can be translated again later.",
        actionText: "Delete",
        actionIntent: "alert",
        onConfirm: () => del(),
    })
    const active = jobIsActive(job.status)
    const busy = retrying || cancelling || deleting

    const download = async () => {
        setDownloading(true)
        try {
            await downloadSubtitleTranslationFile(job.id, password)
        }
        catch {
            toast.error("The subtitle file couldn't be downloaded")
        }
        finally {
            setDownloading(false)
        }
    }

    return (
        <TableRow data-subtitle-translation-job={job.id}>
            <TableCell className="max-w-[14rem] truncate" title={`AniList id ${job.mediaId}`}>
                {animeName(titles, job.mediaId)}
                {job.kind === "sync" && <Badge size="sm" intent="gray" className="ml-2">Timing fix</Badge>}
            </TableCell>
            <TableCell>{job.episode || "-"}</TableCell>
            <TableCell>{job.sourceLang || "-"}</TableCell>
            <TableCell>{targetLabel(job.target)}</TableCell>
            <TableCell>{presetLabel(job.preset)}</TableCell>
            <TableCell>
                <Badge intent={jobStatusIntent(job.status)} title={job.error || undefined}>{jobStatusLabel(job.status)}</Badge>
                {job.error && <p className="text-xs text-[--muted] max-w-[14rem] truncate" title={job.error}>{job.error}</p>}
            </TableCell>
            <TableCell className="min-w-[8rem]">
                <ProgressBar size="sm" value={job.progress} />
                <span className="text-xs text-[--muted]">{job.progress}%</span>
            </TableCell>
            <TableCell>
                <span className={job.warning ? "text-orange-400" : undefined}>{job.linesFallback}</span>
                {job.linesTotal > 0 && <span className="text-xs text-[--muted]"> / {job.linesTotal}</span>}
            </TableCell>
            <TableCell className="whitespace-nowrap text-xs">{formatUnix(job.finishedAt || job.createdAt)}</TableCell>
            <TableCell>
                <div className="flex gap-1 justify-end">
                    {!active && job.kind !== "sync" && (
                        <DropdownMenu trigger={<Button size="xs" intent="gray-subtle" loading={retrying} disabled={busy}>Retry</Button>}>
                            {job.linesFallback > 0 && (
                                <DropdownMenuItem onClick={() => retry({ preset: "" })}>Translate the untranslated lines</DropdownMenuItem>
                            )}
                            {SUBTRANSLATE_PRESETS.map(p => (
                                <DropdownMenuItem key={p.value} onClick={() => retry({ preset: p.value })}>
                                    Translate everything again ({p.label})
                                </DropdownMenuItem>
                            ))}
                        </DropdownMenu>
                    )}
                    {active && <Button size="xs" intent="warning-subtle" loading={cancelling} disabled={busy} onClick={() => cancel()}>Cancel</Button>}
                    {job.linesDone > 0 && (
                        <Button size="xs" intent="gray-subtle" loading={downloading} onClick={download}>Download</Button>
                    )}
                    <Button size="xs" intent="alert-subtle" loading={deleting} disabled={busy} onClick={() => confirmDelete.open()}>Delete</Button>
                </div>
                <ConfirmationDialog {...confirmDelete} />
            </TableCell>
        </TableRow>
    )
}

// ---------------------------------------------------------------------------------------------
// Airing queue
// ---------------------------------------------------------------------------------------------

function AiringCard({ titles }: { titles: Map<number, string> }) {
    const [all, setAll] = React.useState(false)
    const { data: entries, isLoading } = useListSubtitleTranslationAiring({ all })
    return (
        <SettingsCard
            title="New episodes"
            description="Episodes still to air that will be translated as soon as a release is available."
        >
            <div className="space-y-3" data-subtitle-translation-airing>
                <Switch value={all} onValueChange={setAll} label="Show every profile's episodes" side="right" />
                {isLoading ? <LoadingSpinner /> : !entries?.length ? (
                    <p className="text-sm text-[--muted]">Nothing waiting.</p>
                ) : (
                    <div className="overflow-x-auto">
                        <Table>
                            <TableHeader>
                                <TableRow>
                                    <TableHead>Anime</TableHead>
                                    <TableHead>Episode</TableHead>
                                    <TableHead>Airs</TableHead>
                                    <TableHead>Status</TableHead>
                                    <TableHead>Checks</TableHead>
                                    <TableHead>Next check</TableHead>
                                    <TableHead>Why</TableHead>
                                    <TableHead></TableHead>
                                </TableRow>
                            </TableHeader>
                            <TableBody>
                                {entries.map(e => <AiringRow key={e.id} entry={e} titles={titles} />)}
                            </TableBody>
                        </Table>
                    </div>
                )}
            </div>
        </SettingsCard>
    )
}

function AiringRow({ entry, titles }: { entry: SubTranslate_AiringEntry, titles: Map<number, string> }) {
    const { mutate: check, isPending: checking } = useCheckSubtitleTranslationAiring(entry.id)
    const { mutate: cancel, isPending: cancelling } = useCancelSubtitleTranslationAiring(entry.id)
    const open = airingIsOpen(entry.status)
    return (
        <TableRow data-subtitle-translation-airing-entry={entry.id}>
            <TableCell className="max-w-[14rem] truncate">{animeName(titles, entry.mediaId)}</TableCell>
            <TableCell>{entry.episode}</TableCell>
            <TableCell className="whitespace-nowrap text-xs">{formatUnix(entry.airingAt)}</TableCell>
            <TableCell><Badge intent={open ? "blue" : "gray"}>{airingStatusLabel(entry.status)}</Badge></TableCell>
            <TableCell>{entry.attempts}</TableCell>
            <TableCell className="whitespace-nowrap text-xs">{open ? formatUnix(entry.nextCheckAt) : ""}</TableCell>
            <TableCell className="text-xs text-[--muted] max-w-[14rem]">{entry.lastReason}</TableCell>
            <TableCell>
                {open && (
                    <div className="flex gap-1 justify-end">
                        <Button size="xs" intent="gray-subtle" loading={checking} disabled={cancelling} onClick={() => check()}>Check now</Button>
                        <Button size="xs" intent="alert-subtle" loading={cancelling} disabled={checking} onClick={() => cancel()}>Cancel</Button>
                    </div>
                )}
            </TableCell>
        </TableRow>
    )
}

// ---------------------------------------------------------------------------------------------
// Glossary
// ---------------------------------------------------------------------------------------------

function GlossaryCard({ titles }: { titles: Map<number, string> }) {
    const [mediaId, setMediaId] = React.useState(0)
    const options = React.useMemo(() => [
        { value: "0", label: "All anime (global)" },
        ...[...titles.entries()].sort((a, b) => a[1].localeCompare(b[1])).map(([id, t]) => ({ value: String(id), label: t })),
    ], [titles])

    return (
        <SettingsCard
            title="Glossary"
            description="Names and words that must always be translated the same way. Your own entries always win."
        >
            <div className="space-y-3" data-subtitle-translation-glossary>
                <div className="flex flex-col md:flex-row gap-4">
                    <Select
                        label="Anime"
                        value={options.some(o => o.value === String(mediaId)) ? String(mediaId) : undefined}
                        placeholder={animeName(titles, mediaId)}
                        onValueChange={v => setMediaId(Number(v) || 0)}
                        options={options}
                    />
                    <NumberInput
                        label="Or an AniList id"
                        value={mediaId}
                        min={0}
                        formatOptions={{ useGrouping: false }}
                        onValueChange={v => setMediaId(Number.isFinite(v) && v >= 0 ? Math.floor(v) : 0)}
                    />
                </div>
                <GlossaryEditor key={mediaId} mediaId={mediaId} />
            </div>
        </SettingsCard>
    )
}

function GlossaryEditor({ mediaId }: { mediaId: number }) {
    const { data, isLoading } = useGetSubtitleTranslationGlossary(mediaId)
    const { mutate: save, isPending } = useSaveSubtitleTranslationGlossary(mediaId)
    const [rows, setRows] = React.useState<SubTranslate_GlossaryEntry[]>([])
    const [dirty, setDirty] = React.useState(false)
    const [onlyReview, setOnlyReview] = React.useState(false)

    React.useEffect(() => {
        if (data) {
            setRows(data)
            setDirty(false)
        }
    }, [data])

    if (isLoading) return <LoadingSpinner />

    const update = (i: number, patch: Partial<SubTranslate_GlossaryEntry>) => {
        // An entry edited here becomes the user's: locked unless unticked.
        setRows(rs => rs.map((r, j) => (j === i ? { ...r, origin: "user", ...patch } : r)))
        setDirty(true)
    }
    const remove = (i: number) => {
        setRows(rs => rs.filter((_, j) => j !== i))
        setDirty(true)
    }
    const add = () => {
        setOnlyReview(false)
        setRows(rs => [...rs, newGlossaryEntry(mediaId)])
        setDirty(true)
    }

    const visible = rows.map((r, i) => ({ r, i })).filter(({ r }) => !onlyReview || r.review)
    const toReview = rows.filter(r => r.review).length

    return (
        <div className="space-y-3">
            <div className="flex flex-wrap gap-4 items-center">
                <Switch value={onlyReview} onValueChange={setOnlyReview} label={`Only entries to review (${toReview})`} side="right" />
            </div>
            {!visible.length ? (
                <p className="text-sm text-[--muted]">{onlyReview ? "Nothing to review." : "No entries yet."}</p>
            ) : (
                <div className="overflow-x-auto">
                    <Table>
                        <TableHeader>
                            <TableRow>
                                <TableHead>Original</TableHead>
                                <TableHead>Spanish</TableHead>
                                <TableHead>Type</TableHead>
                                <TableHead>Locked</TableHead>
                                <TableHead>To review</TableHead>
                                <TableHead></TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {visible.map(({ r, i }) => (
                                <TableRow key={i}>
                                    <TableCell className="min-w-[10rem]">
                                        <TextInput size="sm" value={r.source} onValueChange={v => update(i, { source: v })} />
                                    </TableCell>
                                    <TableCell className="min-w-[10rem]">
                                        <TextInput size="sm" value={r.target} onValueChange={v => update(i, { target: v })} />
                                    </TableCell>
                                    <TableCell className="min-w-[9rem]">
                                        <Select
                                            size="sm"
                                            value={r.kind}
                                            onValueChange={v => update(i, { kind: v })}
                                            options={GLOSSARY_KINDS.map(k => ({ value: k.value, label: k.label }))}
                                        />
                                    </TableCell>
                                    <TableCell>
                                        <Checkbox value={r.locked} onValueChange={v => update(i, { locked: v === true })} />
                                    </TableCell>
                                    <TableCell>
                                        <Checkbox value={r.review} onValueChange={v => update(i, { review: v === true })} />
                                    </TableCell>
                                    <TableCell>
                                        <Button size="xs" intent="alert-subtle" onClick={() => remove(i)}>Remove</Button>
                                    </TableCell>
                                </TableRow>
                            ))}
                        </TableBody>
                    </Table>
                </div>
            )}
            <div className="flex flex-wrap gap-2">
                <Button size="sm" intent="gray-subtle" onClick={add}>Add entry</Button>
                <Button
                    size="sm"
                    intent="primary"
                    loading={isPending}
                    disabled={!dirty}
                    onClick={() => save({ entries: cleanGlossary(mediaId, rows) })}
                >
                    Save glossary
                </Button>
                {dirty && <span className="text-xs text-[--muted] self-center">Unsaved changes</span>}
            </div>
        </div>
    )
}
