/*
 * Copyright (C) 2026 The Android Open Source Project
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */
package android.soong.java.tests.plugin_outputs_test.annotation;

import javax.annotation.processing.AbstractProcessor;
import javax.annotation.processing.RoundEnvironment;
import javax.annotation.processing.SupportedAnnotationTypes;
import javax.annotation.processing.SupportedOptions;
import javax.annotation.processing.SupportedSourceVersion;
import javax.lang.model.SourceVersion;
import javax.lang.model.element.TypeElement;
import javax.tools.Diagnostic;
import java.io.IOException;
import java.util.Set;

@SupportedAnnotationTypes("android.soong.java.tests.plugin_outputs_test.annotation.DemoAnnotation")
@SupportedSourceVersion(SourceVersion.RELEASE_11)
@SupportedOptions("soong.plugin_outputs.generated_output.txt")
public class DemoProcessor extends AbstractProcessor {

    @Override
    public boolean process(Set<? extends TypeElement> annotations, RoundEnvironment roundEnv) {
        if (annotations.isEmpty()) {
            return false;
        }

        String outputPath = processingEnv.getOptions().get("soong.plugin_outputs.generated_output.txt");
        if (outputPath != null) {
            try {
                // Write to the specified path directly
                java.nio.file.Files.writeString(java.nio.file.Paths.get(outputPath), "This is generated content from DemoProcessor\n");
            } catch (IOException e) {
                processingEnv.getMessager().printMessage(Diagnostic.Kind.ERROR, "Failed to write to " + outputPath + ": " + e.getMessage());
            }
        } else {
             processingEnv.getMessager().printMessage(Diagnostic.Kind.ERROR, "Missing option soong.plugin_outputs.generated_output.txt");
        }

        return true;
    }
}
