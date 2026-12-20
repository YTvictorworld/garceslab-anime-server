import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Field } from "@/components/ui/form"
import React from "react"
import { useFormContext, useWatch } from "react-hook-form"

type SecretSettingFieldProps = {
    /** Form field of the new value. It starts empty: the server never sends the stored one (#288). */
    name: string
    /** Form field (boolean) that asks the server to remove the stored value. */
    clearName: string
    /** Whether the server has one stored (the settings' ...Configured flag). */
    configured: boolean | undefined
    label: string
    placeholder?: string
    help?: React.ReactNode
    onKeyDown?: React.KeyboardEventHandler<HTMLInputElement>
    onInput?: React.FormEventHandler<HTMLInputElement>
}

/**
 * A password or API key of the settings. It shows "configured" with a button to remove it, and
 * only replaces it when a new one is typed: leaving it empty keeps the saved one.
 */
export function SecretSettingField(props: SecretSettingFieldProps) {
    const { name, clearName, configured, label, placeholder, help, onKeyDown, onInput } = props
    const { setValue } = useFormContext()
    const clear = !!useWatch({ name: clearName })
    const lowerLabel = label.toLowerCase()

    return (
        <div className="space-y-2 w-full">
            <Field.Text
                name={name}
                label={configured ? `Replace ${lowerLabel}` : label}
                type="password"
                autoComplete="off"
                placeholder={configured ? `Leave empty to keep the saved ${lowerLabel}` : placeholder}
                help={help ?? "It stays on the server: it is never shown again or sent to your devices or plugins. Changing where it is sent (host, URL or provider) removes it unless you type it again."}
                onKeyDown={onKeyDown}
                onInput={onInput}
            />
            {configured && (
                <div className="flex items-center gap-2 flex-wrap" data-testid={`${name}-status`}>
                    {clear ? (
                        <>
                            <Badge intent="warning">Will be removed when you save</Badge>
                            <Button
                                type="button"
                                size="sm"
                                intent="gray-basic"
                                onClick={() => setValue(clearName, false, { shouldDirty: true })}
                            >
                                Keep {lowerLabel}
                            </Button>
                        </>
                    ) : (
                        <>
                            <Badge intent="success">{label} configured</Badge>
                            <Button
                                type="button"
                                size="sm"
                                intent="alert-basic"
                                onClick={() => setValue(clearName, true, { shouldDirty: true })}
                            >
                                Remove {lowerLabel}
                            </Button>
                        </>
                    )}
                </div>
            )}
        </div>
    )
}
